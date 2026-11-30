package server

// Regression test for the booking identity resolver's lookup key
// (TKT-301, the defect TKT-300's SQL-shape fix exposed).
//
// The bug: booking_grpc.go:145 passes the JWT's `sub` claim, which the
// C-side mint stamps as ident.user_id (signal_envelope.go:317 — the
// tenant-local identity id, a v5 UUID over anchor + channel). The
// resolver gripped `WHERE sub = ?` — but ident.sub holds the
// enrollment-minted OPAQUE login identifier (NewTenantLoginID,
// crypto-random base64; tenant_identity.go:366), which is never a
// UUID and never equals user_id. So every production caller missed:
// "resolve identity for sub <uuid>: sql: no rows in result set".
//
// The fix: grip user_id (UNIQUE per migration 000025), the same key
// class as the authz store's selectTenantIdentByUserSQL.
//
// The earlier TKT-300 test masked this bug by passing the seeded row's
// OWN sub into ResolveIdentity — a value only a test can synthesize.
// This test now mirrors the production caller: sub and user_id seeded
// DISTINCT (as prepTenantCeremony does), the call passes user_id, and
// the negative path pins that a value matching only ident.sub does NOT
// resolve (fail-closed: uuid parse error or no rows).

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// identityVenueDSN is the sanctioned scratch venue (house-rules Test
// database venues: port 15432, never 5432).
const identityVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// pingIdentityVenue fails the test helper with a loud Skipf when the
// venue is unreachable: a closed 15432 normally means the pgtest pod
// is unscheduled, not that the venue is gone.
func pingIdentityVenue(t *testing.T) {
	t.Helper()
	sqldb, err := sql.Open("pgx", identityVenueDSN)
	require.NoError(t, err)
	defer sqldb.Close()
	if err := sqldb.Ping(); err != nil {
		t.Skipf("sanctioned venue unreachable at 15432 (pgtest pod unscheduled?): %v", err)
	}
}

// scratchIdentitySchema mints a unique tenant schema name per run.
func scratchIdentitySchema(t *testing.T) string {
	t.Helper()
	var b [4]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	return "tenant_" + "bkid-" + hex.EncodeToString(b[:])
}

// TestResolveIdentity_LiveVenue is the end-to-end proof that the booking
// identity resolver resolves a TenantIdent row by the JWT-subject class
// (the tenant-local user_id the mint stamps as the token's sub — TKT-301).
// Production seeding is mirrored: ident.sub is an opaque login identifier
// DISTINCT from ident.user_id (as prepTenantCeremony builds them), the
// call passes user_id, and the negative path pins that a value matching
// only ident.sub does NOT resolve.
func TestResolveIdentity_LiveVenue(t *testing.T) {
	pingIdentityVenue(t)
	ctx := context.Background()

	sqldb, err := sql.Open("pgx", identityVenueDSN)
	require.NoError(t, err)
	adminDB := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = adminDB.Close() })

	schema := scratchIdentitySchema(t)
	t.Cleanup(func() {
		_, _ = adminDB.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	_, err = adminDB.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	quoted := `"` + schema + `"`

	// Materialise the ident table from the live TenantIdent model.
	_, err = adminDB.NewCreateTable().
		Model((*models.TenantIdent)(nil)).
		ModelTableExpr(quoted + `."ident"`).
		IfNotExists().
		Exec(ctx)
	require.NoError(t, err, "ident table renders from the live models")

	// Seed an ident row the way the enrollment ceremony builds it:
	// sub = a fresh OPAQUE login identifier, user_id = the DERIVED
	// tenant-local user UUID — two distinct values on the same row.
	userID := uuid.New()
	loginBuf := make([]byte, 24)
	_, err = rand.Read(loginBuf)
	require.NoError(t, err)
	// base64.RawURLEncoding of 24 bytes, NewTenantLoginID's exact form
	// (tenant_identity.go:371): 32 URL-safe chars — no "@", and
	// critically NOT a UUID.
	loginID := base64.RawURLEncoding.EncodeToString(loginBuf)
	require.NotEqual(t, userID.String(), loginID)
	ident := models.TenantIdent{
		Sub:    loginID,
		UserID: userID,
		Record: []byte("fixture-blob"),
	}
	_, err = adminDB.NewInsert().
		Model(&ident).
		ModelTableExpr(quoted + `."ident"`).
		Exec(ctx)
	require.NoError(t, err)

	// ScopeResolver stub: kid (tenant slug) → schema.
	scope := func(_ context.Context, _ string) (authz.TenantResolution, error) {
		return authz.TenantResolution{
			ID:         userID,
			SchemaName: schema,
			Slug:       schema,
		}, nil
	}

	resolver := &bookingIdentityResolver{
		db:    adminDB,
		scope: scope,
	}

	// Positive: the production caller shape — the JWT sub the mint
	// stamps (ident.user_id, a v5 UUID) — resolves to the ConsumerID.
	ci, err := resolver.ResolveIdentity(ctx, schema, userID.String(), booking.RoleConsumer)
	require.NoError(t, err, "ident row carries user_id; the JWT-subject key must resolve it")
	require.Equal(t, userID.String(), ci.ConsumerID,
		"consumer id must be the seeded users.id from the ident row")

	// Negative (fail-closed): a value that matches ONLY the opaque
	// ident.sub is a different identifier class — the booking resolver
	// must not resolve it, or the login identifier becomes an
	// untracked booking alias for the user id. Postgres enforces the
	// separation twice over: a non-UUID string fails uuid parsing
	// (SQLSTATE 22P02) before any row is considered, and even a
	// UUID-shaped-but-unknown value fails with no rows.
	_, err = resolver.ResolveIdentity(ctx, schema, loginID, booking.RoleConsumer)
	require.Error(t, err, "gripping ident.sub must NOT resolve; user_id is the only key")
	require.True(t,
		strings.Contains(err.Error(), "invalid input syntax for type uuid") ||
			errors.Is(err, sql.ErrNoRows) ||
			strings.Contains(err.Error(), "no rows in result set"),
		"a sub-only value must fail with the fail-closed uuid/no-rows class, got: %v", err)
}

// TestBuildBookingSagaService is TKT-302's AC2 wiring proof: the builder
// constructs the PRODUCTION path — booking.NewMemoryStore as the SagaStore
// (no venue needed) plus an injected availability.Store fake — and the
// resulting saga answers the D20a TRI-STATE instead of the
// ErrSlotCheckerUnconfigured the bare construction always returned.
//
// It runs through the real builder, never a parallel re-construction: the
// test would prove nothing about production wiring otherwise.
func TestBuildBookingSagaService(t *testing.T) {
	ctx := context.Background()

	// The deterministic window the shared checker fixtures use:
	// 2026-11-02 is a Monday; the block publishes 09:00-17:00 UTC.
	monBlock := availability.Block{
		ID: "blk-1", ProviderID: "prov-1", Name: "mon-9-17",
		DayOfWeek: 0, StartLocal: "09:00", EndLocal: "17:00",
		Timezone: "UTC", IsActive: true,
	}
	windowSchedule := availability.Schedule{
		Provider: availability.Provider{ID: "prov-1", Timezone: "UTC"},
		Blocks:   []availability.Block{monBlock},
	}
	createArgs := func() booking.CreationArgs {
		return booking.CreationArgs{
			TenantScope:      "tkt302",
			BookingID:        booking.NewBookingID(),
			ProviderID:       "prov-1",
			ConsumerID:       "consumer-1",
			CreatedBy:        "user-1",
			SlotStart:        time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			SlotEnd:          time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			IdempotencyToken: "tkt302-idem-key-0001",
			MaxSlotDuration:  time.Hour,
		}
	}

	t.Run("built saga answers available instead of ErrSlotCheckerUnconfigured", func(t *testing.T) {
		svc := buildBookingSagaService(booking.NewMemoryStore(), &slotCheckerFakeStore{schedule: windowSchedule})
		require.NotNil(t, svc, "the builder must return a usable saga service")

		check, err := svc.ValidateSlot(ctx, createArgs())
		require.NoError(t, err)
		require.Equal(t, booking.SlotOutcomeAvailable, check.Outcome, "the injected checker answers the tri-state")
		require.True(t, check.Available)
	})

	t.Run("built saga answers occupied via the same injected checker", func(t *testing.T) {
		occupied := windowSchedule
		occupied.Bookings = []availability.BookingMarker{{
			ProviderID: "prov-1",
			Start:      time.Date(2026, 11, 2, 10, 30, 0, 0, time.UTC),
			End:        time.Date(2026, 11, 2, 11, 30, 0, 0, time.UTC),
			Status:     "PENDING",
		}}
		svc := buildBookingSagaService(booking.NewMemoryStore(), &slotCheckerFakeStore{schedule: occupied})

		check, err := svc.ValidateSlot(ctx, createArgs())
		require.ErrorIs(t, err, booking.ErrSlotUnavailable)
		require.Equal(t, booking.SlotOutcomeOccupied, check.Outcome)
	})

	t.Run("built saga answers off-schedule via the same injected checker", func(t *testing.T) {
		svc := buildBookingSagaService(booking.NewMemoryStore(), &slotCheckerFakeStore{schedule: windowSchedule})
		off := createArgs()
		off.SlotStart = time.Date(2026, 11, 2, 20, 0, 0, 0, time.UTC) // outside 09:00-17:00
		off.SlotEnd = time.Date(2026, 11, 2, 21, 0, 0, 0, time.UTC)

		check, err := svc.ValidateSlot(ctx, off)
		require.ErrorIs(t, err, booking.ErrSlotOffSchedule)
		require.Equal(t, booking.SlotOutcomeOffSchedule, check.Outcome)
	})

	t.Run("nil checker store fails closed, not ErrSlotCheckerUnconfigured", func(t *testing.T) {
		svc := buildBookingSagaService(booking.NewMemoryStore(), nil)
		_, err := svc.ValidateSlot(ctx, createArgs())
		// D20b's bar is "not the missing-configuration default": the
		// checker IS wired (by construction) and its nil store
		// refuses per call — never the zero-configuration sentinel.
		require.Error(t, err)
		require.False(t, errors.Is(err, booking.ErrSlotCheckerUnconfigured),
			"a built service must never surface ErrSlotCheckerUnconfigured, got: %v", err)
	})
}
