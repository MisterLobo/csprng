package server

// TKT-141 F2, LIVE half: a tenant-local sub must leave the SHARED
// `public.opaque_records` table untouched.
//
// WHY A LIVE TEST IS THE ONLY HONEST FORM OF THIS ASSERTION
//
// The F2 defect is a write to the WRONG TABLE. A hermetic test with an
// in-memory store can assert "the call returned an error"; it cannot
// assert the property that matters — that no row appeared in the shared
// store. And a row count that did not move proves nothing unless the
// count CAN move, so this file also drives a canonical-UUID sub through
// the same code path and requires the count to increase. The F2
// property is therefore "the tenant-local sub is rejected exactly where
// the UUID sub is served", measured on the same table.
//
// WHAT RUNS
//
// The real S2 enrollment (EnrollmentRecordServer.PutRecord with an
// email sub → the tenant ceremony triple), the real Bun record store
// writing `public.opaque_records`, the real Bun membership repository
// driving the tenancy derivation, and the real gRPC surfaces.
//
// CONTRACT (same as internal/authz/tenant_identity_bun_integration_test.go
// and internal/models/tenant_integration_test.go): REQUIRES a local
// Postgres at localhost:5432 and FAILS EXPLICITLY when it is
// unreachable — no t.Skip. A silently skipped live test is how the F2
// class survives a green suite.
//
// ISOLATION: one private scratch DATABASE per test, created from
// template0 with ENCODING 'UTF8' and dropped in t.Cleanup (this
// server's template databases are SQL_ASCII, which the pgx driver
// refuses — the TKT-141 S1 verification precedent). The dev database is
// never a target: not a schema, not a row.
//
// SCHEMA: every table is born from its Bun model (Go-first — the models
// are the source of truth the migrations were rendered from, so this
// file holds no DDL copy of a versioned migration) and the tenant tables
// through the real birth path models.EnsureTenantSchema.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/db"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"google.golang.org/grpc/codes"
)

// allowlistItestDSN is the local server's maintenance database, and the
// base every scratch DSN is derived from. Hardcoded exactly like the
// models/provision/authz live suites — no env indirection, no fallback,
// so a missing database is a loud failure rather than a skip.
const allowlistItestDSN = "postgres://csprng:csprng@localhost:5432"

// allowlistScratchDB is one test's private database plus its DSN (the
// tenant-scoped handles need the DSN, not the platform handle).
type allowlistScratchDB struct {
	Platform *bun.DB
	DSN      string
}

// allowlistItestRandomHex returns n random bytes hex-encoded (scratch
// database and tenant-slug naming).
func allowlistItestRandomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

// allowlistItestOpen opens a Bun handle on dsn and closes it at test end.
func allowlistItestOpen(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open %s: %v", dsn, err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("ping %s: %v", dsn, err)
	}
	return db
}

// openAllowlistScratchDB creates a private UTF8 database, materializes the
// public tables the record surface touches, and returns the platform
// handle plus the DSN. The database is dropped in t.Cleanup.
func openAllowlistScratchDB(t *testing.T) *allowlistScratchDB {
	t.Helper()
	ctx := context.Background()

	// The admin handle is registered FIRST so it runs LAST: the scratch
	// handle must be closed before the drop, and the drop must happen
	// while the admin handle is still open.
	admin := allowlistItestOpen(t, allowlistItestDSN+"/postgres?sslmode=disable")
	name := "csprng_tkt141f2_" + allowlistItestRandomHex(t, 4)
	// SQL_ASCII templates are refused by the driver, hence template0 plus
	// an explicit UTF8 encoding.
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q TEMPLATE template0 ENCODING 'UTF8'`, name)); err != nil {
		t.Fatalf("create scratch database %q: %v", name, err)
	}
	t.Cleanup(func() {
		//nolint:errcheck // best-effort teardown; must not mask the test result
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + fmt.Sprintf("%q", name) + ` WITH (FORCE)`)
	})

	dsn := allowlistItestDSN + "/" + name + "?sslmode=disable"
	scratch := allowlistItestOpen(t, dsn)
	// Go-first: the tables come from their own Bun models, so this file
	// carries no DDL copy of a versioned migration.
	for _, m := range []any{
		(*models.Tenant)(nil),
		(*models.User)(nil),
		(*models.Membership)(nil),
		(*models.B1Admin)(nil),
		(*models.OpaqueRecord)(nil),
	} {
		if _, err := scratch.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
			t.Fatalf("create %T in the scratch DB: %v", m, err)
		}
	}
	return &allowlistScratchDB{Platform: scratch, DSN: dsn}
}

// TestPutRecordTenantLocalSubLeavesTheSharedTableUnchanged is the F2 live
// pin: after a real S2-style enrollment, presenting the tenant-local sub to
// PutRecord must not add a row to `public.opaque_records` — while a
// positively-established B1 operator, through the same surfaces and the same
// store, must.
//
// TKT-141 F2, both layers, measured on the real table: the tenant-local sub
// (43-char base64url, refused by the ALLOWLIST) and a membership-less
// canonical UUID (allowlisted, refused by the REASON rule, ruling 4 of 4) both
// leave the count where it was, and each is also checked by name; the B1
// operator is backed by a real `b1_admins` row, because an empty tenant must
// be earned rather than assumed.
func TestPutRecordTenantLocalSubLeavesTheSharedTableUnchanged(t *testing.T) {
	ctx := context.Background()
	s := openAllowlistScratchDB(t)
	platform, dsn := s.Platform, s.DSN
	slug := "tkt141f2-" + allowlistItestRandomHex(t, 3)

	// The tenant is registered in the directory with the schema the naming
	// rule gives it, and its tables are born by the real birth path.
	tenantID := uuid.New()
	if _, err := platform.NewInsert().Model(&models.Tenant{
		ID: tenantID, Subdomain: slug, Slug: slug, Name: "F2 " + slug,
		SchemaName: authz.ChannelSchemaName(slug), Status: "active",
	}).Exec(ctx); err != nil {
		t.Fatalf("seed tenant %q: %v", slug, err)
	}
	// The shared membership read runs inside RunInTxWithRLS (TKT-129), which
	// fails closed without a tenant scope in ctx — in production the
	// CSPRNG_DEFAULT_APP_SLUG interceptor supplies it. Present it here so the
	// control sub reaches the WRITE, not an RLS guard error.
	ctx = db.WithTenantContext(ctx, tenantID, false)
	if err := models.EnsureTenantSchema(ctx, platform, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}
	tenantHandle, err := models.NewSchemaScopedDB(dsn, authz.ChannelSchemaName(slug))
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	t.Cleanup(func() { _ = tenantHandle.Close() })

	// The production seams, wired over the scratch database: the shared
	// record store, the shared membership repository, the tenant identity
	// store, and the directory.
	store := authz.NewBunOpaqueRecordRepository(platform)
	repo := authz.NewBunMembershipRepository(platform)
	tenantIdent := authz.NewBunTenantIdentityStore(platform, func(schema string) (*bun.DB, error) {
		return models.NewSchemaScopedDB(dsn, schema)
	})
	inner := &RecordGRPCServer{Svc: &RecordService{
		Store:         store,
		Repo:          repo,
		PeerAllowlist: []string{"signal"},
		PeerIdentity:  func(context.Context) string { return "signal" },
	}}
	srv := &EnrollmentRecordServer{inner: inner, enroll: &EnrollmentWiring{
		DefaultAppSlug: slug,
		Deps: authz.EnrollmentDeps{
			Users:       authz.NewBunUserDirectory(platform),
			Members:     repo,
			Records:     store,
			Tenants:     authz.NewBunTenantDirectory(platform),
			TenantIdent: tenantIdent,
			Invites:     authz.NewInMemoryInviteDirectory(),
		},
	}}

	// ---- The S2-style enrollment, through the wired door. ----
	email := "f2-" + allowlistItestRandomHex(t, 2) + "@example.com"
	if _, err := srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("tenant-envelope-live")}); err != nil {
		t.Fatalf("S2-style enrollment: %v", err)
	}
	// The tenant-local sub, read off the tenant's own table — the value a
	// channel-carrying client would present once S3 lands.
	var tenantLocal string
	if err := tenantHandle.NewRaw(`SELECT sub FROM ident`).Scan(ctx, &tenantLocal); err != nil {
		t.Fatalf("read the tenant-local login identifier: %v", err)
	}
	if len(tenantLocal) != 43 {
		t.Fatalf("tenant-local sub is %d chars, want 43 (the F2 premise)", len(tenantLocal))
	}

	// ---- The property: the shared table does not move. ----
	before := allowlistRecordCount(t, platform)
	for name, surface := range allowlistPutSurfaces(inner, srv) {
		_, err := surface.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: tenantLocal, Record: []byte("must-not-be-stored")})
		if err == nil {
			t.Fatalf("%s: the shared writer served a tenant-local sub", name)
		}
		if code := grpcCodeOf(t, err); code != codes.InvalidArgument {
			t.Errorf("%s: want the generic invalid-request shape, got %v (%v)", name, code, err)
		}
	}
	if after := allowlistRecordCount(t, platform); after != before {
		t.Errorf("public.opaque_records rows = %d, want %d — a tenant-local sub became a second authority", after, before)
	}

	// ---- The membership-less canonical UUID: the reason rule, live. ----
	// This is the sub the hermetic positive control used to present, and the
	// one ruling 4 of 4 makes a REFUSAL: a canonical UUID is on the
	// shared-regime allowlist, so the shape gate admits it, yet it holds no
	// `b1_admins` row and no membership, so the derivation returns a bare
	// ErrNoTenancy. Pre-fix, that landed a tenant-less row here — a global
	// authority for the sub, measured on the real table below.
	membershipLess := uuid.New().String()
	require.True(t, authz.SharedRegimeSubAllowlisted(membershipLess),
		"premise: the shape gate admits this sub, so the refusal is the reason rule's")
	for name, surface := range allowlistPutSurfaces(inner, srv) {
		if _, err := surface.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: membershipLess, Record: []byte("must-not-be-stored")}); err == nil {
			t.Fatalf("%s: the shared writer served a subject with no positive B1 reason", name)
		}
	}
	if got := allowlistRecordCount(t, platform); got != before {
		t.Errorf("public.opaque_records rows = %d, want %d — a membership-less UUID became a tenant-less global authority", got, before)
	}

	// ---- The anti-vacuity control: the count CAN move. ----
	// A POSITIVELY ESTABLISHED B1 operator is the shape the shared regime
	// legitimately serves: a real `b1_admins` row, which is the only reason
	// authz.DeriveTenancy reports an empty tenant (mint.go: deriveTenancyForUID).
	// Without this the "unchanged" assertions above could pass on a store that
	// is simply not writing anything.
	operator := uuid.New()
	if _, err := platform.NewInsert().Model(&models.B1Admin{UserID: operator, GrantedAt: time.Now()}).Exec(ctx); err != nil {
		t.Fatalf("seed the b1_admins row the control depends on: %v", err)
	}
	uuidSub := operator.String()
	if _, err := srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: uuidSub, Record: []byte("shared-envelope-live")}); err != nil {
		t.Fatalf("a positively-established B1 operator must still be written by the shared path: %v", err)
	}
	if got := allowlistRecordCount(t, platform); got != before+1 {
		t.Errorf("public.opaque_records rows = %d, want %d — the shared path is inert, so the F2 assertion above proves nothing", got, before+1)
	}
	var stored struct {
		TenantID *uuid.UUID `bun:"tenant_id"`
		UserID   *uuid.UUID `bun:"user_id"`
		Record   []byte     `bun:"record"`
	}
	if err := db.RunInTxWithRLS(allowlistB1Scope(ctx), platform, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT tenant_id, user_id, record FROM public.opaque_records WHERE sub = ?`, uuidSub).Scan(ctx, &stored)
	}); err != nil {
		t.Fatalf("read the shared record back: %v", err)
	}
	if string(stored.Record) != "shared-envelope-live" {
		t.Errorf("stored record bytes = %q, want the presented envelope", string(stored.Record))
	}
	if stored.TenantID != nil {
		t.Errorf("tenant_id = %s, want NULL (the shared/B1 binding)", stored.TenantID)
	}
	// Clause (e), asserted on the real row: a tenant-less write must not
	// populate user_id, or the row becomes reachable by the operator read
	// arm's anchor-id key and the demotion is a lie.
	if stored.UserID != nil {
		t.Errorf("user_id = %s, want NULL — the tenant-less write populated user_id (ruling 1 of 4, clause (e))", stored.UserID)
	}
	// And the membership-less UUID still has no row — asserted by NAME, not
	// only by count, so a future re-keying cannot hide behind the total.
	//
	// TKT-196: the absence is read as a MISS, and only a miss. Treating
	// every error as "no row" would let an RLS refusal (42704 on an
	// unset GUC) read as proof that the row is absent — the same
	// "a control reporting a state it never exercised" shape the count
	// assertions above are built to exclude. sql.ErrNoRows is the only
	// error that means "absent"; anything else is the probe failing and
	// says nothing about the table.
	for _, absent := range []string{tenantLocal, membershipLess} {
		var present string
		readErr := db.RunInTxWithRLS(allowlistB1Scope(ctx), platform, nil, func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(`SELECT sub FROM public.opaque_records WHERE sub = ?`, absent).Scan(ctx, &present)
		})
		switch {
		case readErr == nil:
			t.Errorf("a row exists for %q in the shared table (%d bytes)", present, len(absent))
		case !errors.Is(readErr, sql.ErrNoRows):
			t.Fatalf("probe for %q failed for a reason other than absence (%v): the absence assertion below proves nothing", absent, readErr)
		}
	}
}

// allowlistB1Scope is the RLS scope the shared-table reads in this file
// need (TKT-196).
//
// These are PLATFORM reads: the assertions are about rows the shared
// regime writes with tenant_id IS NULL, and about subs that must have NO
// row anywhere in the table. A tenant scope cannot express either — a
// tenant scope sees NULL-tenant rows (the policy's `tenant_id IS NULL`
// arm) but would hide any row a bug attached to a real tenant, which is
// exactly the "a future re-keying cannot hide behind the total" property
// the count assertions exist to protect.
//
// B1 is a REAL scope on this table, not a vacuous one:
// public.opaque_records is the one protected table whose policy carries a
// B1 arm — `current_setting('app.is_b1_admin', true) = 'true' OR ...`
// (000011_rls_enforcement.up.sql:134) — so B1 is evaluated as
// "every row visible". Measured on the dev venue as csprng_rls_test:
// B1 sees 53 of 53 rows, so a B1-scoped absence assertion still means
// absence. This is the same scope shape migration
// 000027_opaque_records_demotion_erasure.up.sql:55-56 sets for its own
// census statements.
//
// uuid.Nil is the tenant half and is never reached while the B1 flag is
// set; it is present because both GUCs are what the policy's other arms
// read, and a Nil tenant is the value that keeps the statement valid
// rather than erroring if the policy is ever re-read without the flag.
// (It is NOT interchangeable with the memberships shape — see
// TestBunTenantAcceptPendingAdminInviteLive's note in
// internal/authz, where B1 is vacuous because that policy has no B1 arm.)
func allowlistB1Scope(ctx context.Context) context.Context {
	return db.WithTenantContext(ctx, uuid.Nil, true)
}

// allowlistRecordCount counts the shared verifier table.
//
// The parameter is named platform (not db) so the internal/db package is
// reachable in the body: the count is a B1-scoped read, so it needs the
// RLS contract, and a parameter named db would shadow it.
func allowlistRecordCount(t *testing.T, platform *bun.DB) int {
	t.Helper()
	var n int
	if err := db.RunInTxWithRLS(allowlistB1Scope(context.Background()), platform, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.opaque_records`).Scan(ctx, &n)
	}); err != nil {
		t.Fatalf("count public.opaque_records: %v", err)
	}
	return n
}
