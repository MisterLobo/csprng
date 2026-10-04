package models

// TKT-213 live-Postgres tests for the bookings single-winner slot
// exclusion.
//
// CONTRACT: same as tenant_integration_test.go — these tests REQUIRE the
// dev DB (postgres://csprng:csprng@localhost:5432/csprng?sslmode=require)
// and FAIL EXPLICITLY when it is unreachable. Scratch schemas only,
// dropped in Cleanup. Helpers (openItestDB, randomScratchSlug,
// dropScratchSchemaAfter, quoteIdent) live in tenant_integration_test.go.
//
// WHAT IS PROVEN HERE vs ON THE TEMPLATE. This file proves the RUNTIME
// half — EnsureTenantSchema must give every materialised tenant schema the
// constraint, and the database must then reject a second overlapping
// occupying row with SQLSTATE 23P01. The TEMPLATE half (tenant_template.
// bookings, i.e. what the migration chain installs) is chain-level work and
// is proven by applying 000030 to a dedicated venue and inspecting
// pg_constraint; TestBookingSlotExclusionOnTemplateWhenChainApplied below
// picks that up automatically whenever the dev DB itself carries an
// applied chain. The two halves cannot diverge in any case: the same Go
// descriptor renders both, and
// internal/booking.TestBookingSlotExclusionMigrationCarriesTheClause
// asserts the migration file carries that rendering verbatim.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/uptrace/bun"
)

// exclusionViolationCode is the SQLSTATE an EXCLUDE violation raises. It is
// NOT 23505 (unique_violation), which is bookings.idempotency_key's
// dedupe-key violation with its own meaning — conflating the two would make
// a lost slot indistinguishable from an idempotent replay.
const exclusionViolationCode = "23P01"

// undefinedTableCode is the SQLSTATE for a relation that does not exist —
// how the template probe below detects a database with no applied chain.
const undefinedTableCode = "42P01"

// insertItestBooking inserts one booking row into schema.bookings with
// every NOT NULL column supplied explicitly, so a failure names the
// constraint under test rather than a missing column.
func insertItestBooking(t *testing.T, ctx context.Context, db *bun.DB, schema string, providerID uuid.UUID, consumerID uuid.UUID, status string, start, end time.Time) {
	t.Helper()
	_, err := db.ExecContext(ctx,
		`INSERT INTO `+quoteIdent(schema)+`.bookings
			(org_id, provider_id, consumer_id, session_id, status, idempotency_key, slot_start, slot_end, created_by)
		 VALUES (?, ?, ?, NULL, ?, NULL, ?, ?, ?)`,
		"tkt-213", providerID, consumerID, status, start, end, "tkt-213")
	if err != nil {
		t.Fatalf("insert %s booking %s..%s: %v", status, start.Format(time.RFC3339), end.Format(time.RFC3339), err)
	}
}

// exclusionViolationCodeOf returns the SQLSTATE carried by err, or "".
func exclusionViolationCodeOf(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// TestBookingSlotExclusionEnforcedOnMaterializedTenant proves the runtime
// half end to end on a REAL database:
//
//   - EnsureTenantSchema creates bookings_slot_no_overlap on a fresh
//     per-tenant schema (the guarantee must not exist only in the
//     template);
//   - its pg_get_constraintdef text carries the GiST elements, the partial
//     predicate and no DEFERRABLE;
//   - a second OVERLAPPING occupying row is refused with 23P01 (not
//     23505);
//   - an ADJACENT row ([11:00,12:00) after [10:00,11:00)) is accepted —
//     half-open [), back-to-back slots are the normal case;
//   - the same window under a DIFFERENT provider is accepted — the
//     invariant is scoped per provider;
//   - an overlapping CANCELLED row is accepted, and a second overlapping
//     CANCELLED row is accepted too — a blanket constraint would let a
//     cancelled booking block its own slot forever.
func TestBookingSlotExclusionEnforcedOnMaterializedTenant(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, db, slug)

	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}

	// 1. The constraint exists on the materialised schema, with the shape
	//    the Go descriptor rendered.
	var def string
	if err := db.QueryRowContext(ctx,
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		 WHERE conname = ? AND connamespace = to_regnamespace(?)`,
		"bookings_slot_no_overlap", schema).Scan(&def); err != nil {
		t.Fatalf("read bookings_slot_no_overlap in %q: %v", schema, err)
	}
	for _, want := range []string{
		"EXCLUDE USING gist",
		"provider_id WITH =",
		"tstzrange(slot_start, slot_end) WITH &&",
		"WHERE",
		"pending",
		"held",
		"confirmed",
	} {
		if !strings.Contains(def, want) {
			t.Errorf("constraint def missing %q — got: %s", want, def)
		}
	}
	if strings.Contains(strings.ToUpper(def), "DEFERRABLE") {
		t.Errorf("constraint is deferrable; ADR-007 §M6 requires immediate checking — got: %s", def)
	}
	// The partial predicate must not carry a non-occupying state: a
	// CANCELLED row in the predicate would make a cancelled booking block
	// its own window forever.
	for _, unwanted := range []string{"cancelled", "expired", "released", "completed", "no_show"} {
		if strings.Contains(def, "'"+unwanted+"'") {
			t.Errorf("constraint def includes non-occupying status %q: %s", unwanted, def)
		}
	}

	// 2. Enforcement. Window and provider are fixed; each case varies one
	//    thing so a failure names the rule it broke.
	providerA, providerB := uuid.New(), uuid.New()
	base := time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC)
	insertItestBooking(t, ctx, db, schema, providerA, uuid.New(), "pending", base, base.Add(time.Hour))

	t.Run("overlapping occupying row is refused with 23P01", func(t *testing.T) {
		_, err := db.ExecContext(ctx,
			`INSERT INTO `+quoteIdent(schema)+`.bookings
				(org_id, provider_id, consumer_id, session_id, status, idempotency_key, slot_start, slot_end, created_by)
			 VALUES (?, ?, ?, NULL, ?, NULL, ?, ?, ?)`,
			"tkt-213", providerA, uuid.New(), "pending", base.Add(30*time.Minute), base.Add(90*time.Minute), "tkt-213")
		if err == nil {
			t.Fatal("overlapping pending booking was accepted; the single-winner guarantee is not enforced")
		}
		if got := exclusionViolationCodeOf(err); got != exclusionViolationCode {
			t.Errorf("overlap error SQLSTATE = %q, want %q (err: %v)", got, exclusionViolationCode, err)
		}
	})

	t.Run("adjacent slot is accepted", func(t *testing.T) {
		insertItestBooking(t, ctx, db, schema, providerA, uuid.New(), "confirmed",
			base.Add(time.Hour), base.Add(2*time.Hour))
	})

	t.Run("same window for another provider is accepted", func(t *testing.T) {
		insertItestBooking(t, ctx, db, schema, providerB, uuid.New(), "held", base, base.Add(time.Hour))
	})

	t.Run("overlapping cancelled rows are accepted", func(t *testing.T) {
		// A cancelled row must not block its own slot, and must not
		// collide with another cancelled row: the provider's inventory has
		// to stay rebookable after a cancellation (ADR-007 §2.3).
		insertItestBooking(t, ctx, db, schema, providerA, uuid.New(), "cancelled", base, base.Add(time.Hour))
		insertItestBooking(t, ctx, db, schema, providerA, uuid.New(), "cancelled", base, base.Add(time.Hour))
	})
}

// TestBookingSlotExclusionOnTemplateWhenChainApplied checks the TEMPLATE
// shape whenever the database it runs against carries an applied migration
// chain. The chain itself is not applied here — applying it is destructive
// work owned by the RLS venue lane (six irreversible steps), and pointing
// this at a developer database to force the shape would be exactly the
// accident that lane exists to prevent. When tenant_template is absent the
// test records where the template proof lives instead of silently passing.
func TestBookingSlotExclusionOnTemplateWhenChainApplied(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)

	var def string
	err := db.QueryRowContext(ctx,
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		 WHERE conrelid = 'tenant_template.bookings'::regclass AND contype = 'x'`).Scan(&def)
	if exclusionViolationCodeOf(err) == undefinedTableCode {
		t.Logf("tenant_template.bookings does not exist in %s (no chain applied); the template proof is the 000030 application to a dedicated venue recorded in TKT-213's Verification", itestDBURL)
		return
	}
	if err != nil {
		t.Fatalf("read the template exclusion constraint: %v", err)
	}
	for _, want := range []string{"EXCLUDE USING gist", "tstzrange(slot_start, slot_end) WITH &&"} {
		if !strings.Contains(def, want) {
			t.Errorf("template constraint def missing %q — got: %s", want, def)
		}
	}
}
