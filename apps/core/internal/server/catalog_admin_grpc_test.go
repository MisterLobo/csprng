package server

// TKT-316n Stage C-2a — handler-level pins for CatalogAdminService.
//
// Two halves:
//
//  1. Hermetic (always runs, no infra): the assertion gate boundary
//     (absent credential, cross-tenant tid mismatch, tid echo), the
//     in-band subject/snapshot refusals (never reach the directory or
//     the pipeline), the refusal-class mapping from the pipeline's
//     Outcome onto the wire (1:1, closed set, failed_rung de-masking),
//     the batch pass-through into CommitOverrides, and the fail-closed
//     defaults (no DSN, no seams).
//  2. Venue-coupled (pgtest 15432 only, never 5432): the real 000001 /
//     000002 / 000004 / 000052 / 000053 pair applied to a disposable
//     per-package scratch database; the BunTenantDirectory resolves
//     the binding over public.tenants; the happy path commits 4
//     overrides + the single outbox row in the tenant schema; the
//     floor-escalation rollback commits nothing; a re-commit of the
//     same snapshot refuses `snapshot_mismatch`; the cross-tenant
//     caller is denied before any write (binding isolation).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/catalog"
	catalogadminv1 "github.com/csprng/core/internal/grpc/pb/csprng/catalog_admin/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

// --- hermetic fixture ---------------------------------------------------

type catalogAdminFx struct {
	directory *authz.InMemoryTenantDirectory
	ident     *authz.InMemoryTenantIdentityStore
	repo      *authz.InMemoryMembershipRepository
	anchor    uuid.UUID
	tids      map[string]uuid.UUID
}

func newCatalogAdminFx(t *testing.T) *catalogAdminFx {
	t.Helper()
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_SECRET", "tenant-admin-assertion-integration-secret")
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER", "")
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE", "")
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS", "")

	fx := &catalogAdminFx{anchor: uuid.New(), tids: map[string]uuid.UUID{}}
	fx.ident = authz.NewInMemoryTenantIdentityStore()
	fx.repo = authz.NewInMemoryMembershipRepository()
	fx.repo.TenantIdent = fx.ident
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@catalog.example")
	fx.directory = authz.NewInMemoryTenantDirectory()
	return fx
}

// seedTenant rows the directory and records the id.
func (fx *catalogAdminFx) seedTenant(slug string) uuid.UUID {
	id, ok := fx.tids[slug]
	if !ok {
		id = uuid.New()
		fx.tids[slug] = id
	}
	fx.directory.SeedTenantRow(slug, id, true, "tenant_"+slug)
	return id
}

// grant seeds an ACTIVE b2.org_admin membership for the anchor-derived
// identity in the slug's channel.
func (fx *catalogAdminFx) grant(t *testing.T, slug string, roles ...authz.Role) {
	t.Helper()
	ch, err := authz.ResolveTenantChannel(context.Background(), fx.directory, slug)
	require.NoError(t, err)
	derived, err := authz.DeriveTenantUserID(fx.anchor, ch)
	require.NoError(t, err)
	fx.ident.SeedTenantRolesForTest(ch, derived, roles...)
}

// srv builds the handler under test; DSN is deliberately empty (hermetic
// paths must never reach the handle opener unless a seam is injected).
func (fx *catalogAdminFx) srv() *CatalogAdminGRPCServer {
	return &CatalogAdminGRPCServer{
		DSN:                "",
		AssertionDirectory: fx.directory,
		AssertionIndexer:   &stubBlindIndexer{},
		AssertionAnchors:   fx.repo,
		AssertionRoles:     fx.repo,
	}
}

func catalogAdminAssertionCtx(token string) context.Context {
	if token == "" {
		return context.Background()
	}
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-tenant-assertion", token))
}

func catalogAdminItems() []*catalogadminv1.OverrideItem {
	return []*catalogadminv1.OverrideItem{
		{RungKey: "consumer-pro", Interval: "month", UnitAmountMinor: 1500, Currency: "USD"},
		{RungKey: "consumer-premium", Interval: "year", UnitAmountMinor: 30000, Currency: "USD"},
		{RungKey: "guardian-solo", Interval: "month", UnitAmountMinor: 800, Currency: "USD"},
		{RungKey: "org-starter", Interval: "month", UnitAmountMinor: 4900, Currency: "USD"},
	}
}

func catalogAdminSaveReq(slug, snapshot string, items []*catalogadminv1.OverrideItem) *catalogadminv1.SaveOverridesRequest {
	return &catalogadminv1.SaveOverridesRequest{
		TenantSlug:     slug,
		SnapshotId:     snapshot,
		Items:          items,
		IdempotencyKey: []byte{0x00, 0x01, 0x02, 0xff},
	}
}

// recordingCommit is a commit seam capturing the batch and returning a
// scripted outcome.
type recordingCommit struct {
	outcome catalog.Outcome
	err     error
	batch   catalog.OverrideBatch
	called  bool
}

func (r *recordingCommit) fn() func(ctx context.Context, db *bun.DB, batch catalog.OverrideBatch) (catalog.Outcome, error) {
	return func(_ context.Context, _ *bun.DB, batch catalog.OverrideBatch) (catalog.Outcome, error) {
		r.called = true
		r.batch = batch
		return r.outcome, r.err
	}
}

func lazyBunDB(t *testing.T) func(ctx context.Context, schema string) (*bun.DB, error) {
	t.Helper()
	return func(context.Context, string) (*bun.DB, error) {
		// Lazy handle: no connection is established until first use,
		// and the stubbed commit never uses it.
		sqldb, err := sql.Open("pgx", "postgres://127.0.0.1:1/none")
		if err != nil {
			t.Fatalf("open lazy db: %v", err)
		}
		return bun.NewDB(sqldb, pgdialect.New()), nil
	}
}

// --- (1) hermetic -------------------------------------------------------

func TestCatalogAdminSaveOverridesRequiresAssertion(t *testing.T) {
	fx := newCatalogAdminFx(t)
	fx.seedTenant("acme-market")
	fx.grant(t, "acme-market", authz.Role("b2.org_admin"))

	srv := fx.srv()
	_, err := srv.SaveOverrides(catalogAdminAssertionCtx(""), catalogAdminSaveReq("acme-market", uuid.NewString(), catalogAdminItems()))
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
}

func TestCatalogAdminSaveOverridesRejectsBadSnapshotUUID(t *testing.T) {
	fx := newCatalogAdminFx(t)
	tid := fx.seedTenant("acme-market")
	fx.grant(t, "acme-market", authz.Role("b2.org_admin"))

	commit := &recordingCommit{outcome: catalog.Outcome{Accepted: true, SnapshotID: uuid.New()}}
	fxCommit := fx.srv()
	fxCommit.commit = commit.fn()
	fxCommit.openTenantDB = lazyBunDB(t)

	for _, bad := range []struct{ name, snapshot string }{
		{"not a uuid", "not-a-uuid"},
		{"empty", ""},
		{"v1 grammar", "00000000-0000-1000-8000-000000000000"},
		{"v7 grammar", "00000000-0000-7000-8000-000000000000"},
		{"nil uuid", "00000000-0000-0000-0000-000000000000"},
		{"truncated", "550e8400-e29b-41d4-a716"},
	} {
		t.Run(bad.name, func(t *testing.T) {
			assertion := mintTenantAssertion(t, tid, "acme-market", "admin@catalog.example", "b2.org_admin")
			resp, err := fxCommit.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq("acme-market", bad.snapshot, catalogAdminItems()))
			require.NoError(t, err)
			require.False(t, resp.GetAccepted())
			require.Equal(t, catalog.RefusalShapeCheck, resp.GetRefusalClass())
			require.Equal(t, "", resp.GetFailedRung())
			require.Equal(t, catalog.PolicyVersion, resp.GetPolicyVersion())
		})
	}
	require.False(t, commit.called, "commit seam must not be reached on an in-band refusal")
}

func TestCatalogAdminSaveOverridesRefusesNonLBSlugs(t *testing.T) {
	fx := newCatalogAdminFx(t)
	// The directory FailAll's any lookup: the in-band subject refusal
	// must short-circuit BEFORE any directory read — proof by outage.
	fx.directory.FailAll(errors.New("directory must not be reached"))

	// The empty slug is special: the assertion itself can never carry an
	// empty tenant_slug (the verifier refuses it), so mint the assertion
	// for a DIFFERENT tenant and send the empty slug on the request —
	// the in-band subject refusal must fire on the REQUEST value.
	{
		assertion := mintTenantAssertion(t, uuid.New(), "acme-market", "admin@catalog.example", "b2.org_admin")
		commit := &recordingCommit{outcome: catalog.Outcome{Accepted: true, SnapshotID: uuid.New()}}
		srv := fx.srv()
		srv.commit = commit.fn()
		srv.openTenantDB = lazyBunDB(t)

		resp, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq("", uuid.NewString(), catalogAdminItems()))
		require.NoError(t, err)
		require.False(t, resp.GetAccepted())
		require.Equal(t, catalog.RefusalSubjectRejected, resp.GetRefusalClass())
		require.False(t, commit.called, "commit seam must not be reached on an in-band refusal")
	}

	for _, slug := range []string{"Acme", "acme_market", "-acme", "acme-", "platform", strings.Repeat("a", 64), "acme..market"} {
		name := slug
		t.Run(name, func(t *testing.T) {
			commit := &recordingCommit{outcome: catalog.Outcome{Accepted: true, SnapshotID: uuid.New()}}
			srv := fx.srv()
			srv.commit = commit.fn()
			srv.openTenantDB = lazyBunDB(t)

			assertion := mintTenantAssertion(t, uuid.New(), slug, "admin@catalog.example", "b2.org_admin")
			resp, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq(slug, uuid.NewString(), catalogAdminItems()))
			require.NoError(t, err)
			require.False(t, resp.GetAccepted())
			require.Equal(t, catalog.RefusalSubjectRejected, resp.GetRefusalClass())
			require.Empty(t, resp.GetFailedRung())
			require.False(t, commit.called, "commit seam must not be reached on an in-band refusal")
		})
	}
}

func TestCatalogAdminSaveOverridesHappyPathHermetic(t *testing.T) {
	fx := newCatalogAdminFx(t)
	slug := "acme-market"
	tid := fx.seedTenant(slug)
	fx.grant(t, slug, authz.Role("b2.org_admin"))

	snapshot := uuid.New()
	commit := &recordingCommit{outcome: catalog.Outcome{Accepted: true, SnapshotID: snapshot}}
	srv := fx.srv()
	srv.commit = commit.fn()
	srv.openTenantDB = lazyBunDB(t)

	assertion := mintTenantAssertion(t, tid, slug, "admin@catalog.example", "b2.org_admin")
	resp, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq(slug, snapshot.String(), catalogAdminItems()))
	require.NoError(t, err)
	require.True(t, resp.GetAccepted())
	require.Equal(t, snapshot.String(), resp.GetSnapshotId())
	require.Equal(t, "", resp.GetRefusalClass())
	require.Equal(t, "", resp.GetFailedRung())
	require.Equal(t, catalog.PolicyVersion, resp.GetPolicyVersion())

	// The batch pass-through: verbatim tuples, caller slug, v4 snapshot.
	require.True(t, commit.called)
	require.Equal(t, slug, commit.batch.TenantSlug)
	require.Equal(t, snapshot, commit.batch.SnapshotUUID)
	require.Len(t, commit.batch.Items, 4)
	require.Equal(t, "org-starter", commit.batch.Items[3].RungKey)
	require.Equal(t, int64(4900), commit.batch.Items[3].UnitAmountMinor)
}

func TestCatalogAdminSaveOverridesFloorEscalationMaps(t *testing.T) {
	fx := newCatalogAdminFx(t)
	slug := "acme-market"
	tid := fx.seedTenant(slug)
	fx.grant(t, slug, authz.Role("b2.org_admin"))
	snapshot := uuid.New()

	commit := &recordingCommit{outcome: catalog.Outcome{
		Accepted:      false,
		RefusalClass:  catalog.RefusalFloorEscalation,
		FailureMarker: "rung_key=consumer-pro",
	}}
	srv := fx.srv()
	srv.commit = commit.fn()
	srv.openTenantDB = lazyBunDB(t)

	assertion := mintTenantAssertion(t, tid, slug, "admin@catalog.example", "b2.org_admin")
	resp, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq(slug, snapshot.String(), catalogAdminItems()))
	require.NoError(t, err)
	require.False(t, resp.GetAccepted())
	require.Equal(t, catalog.RefusalFloorEscalation, resp.GetRefusalClass())
	require.Equal(t, "consumer-pro", resp.GetFailedRung())
	require.Equal(t, snapshot.String(), resp.GetSnapshotId())
}

func TestCatalogAdminSaveOverridesOverrideInsertFailedMaps(t *testing.T) {
	fx := newCatalogAdminFx(t)
	slug := "acme-market"
	tid := fx.seedTenant(slug)
	fx.grant(t, slug, authz.Role("b2.org_admin"))
	snapshot := uuid.New()

	// The pipeline's sentinel for this class deliberately carries no
	// SQL driver text; the handler must surface the class and nothing
	// else on the wire.
	commit := &recordingCommit{
		outcome: catalog.Outcome{Accepted: false, RefusalClass: catalog.RefusalOverrideInsertFail},
		err:     errors.New("catalog: override row insert failed (transaction rolled back)"),
	}
	srv := fx.srv()
	srv.commit = commit.fn()
	srv.openTenantDB = lazyBunDB(t)

	assertion := mintTenantAssertion(t, tid, slug, "admin@catalog.example", "b2.org_admin")
	resp, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq(slug, snapshot.String(), catalogAdminItems()))
	require.NoError(t, err, "domain refusals ride in-band, never as a gRPC status error")
	require.False(t, resp.GetAccepted())
	require.Equal(t, catalog.RefusalOverrideInsertFail, resp.GetRefusalClass())
	require.Equal(t, "", resp.GetFailedRung())
	require.NotContains(t, resp.GetRefusalClass(), "SQL")
}

func TestCatalogAdminSaveOverridesFailsClosedWithoutDSN(t *testing.T) {
	fx := newCatalogAdminFx(t)
	slug := "acme-market"
	tid := fx.seedTenant(slug)
	fx.grant(t, slug, authz.Role("b2.org_admin"))

	srv := fx.srv() // DSN empty, no seams
	snapshot := uuid.New()
	assertion := mintTenantAssertion(t, tid, slug, "admin@catalog.example", "b2.org_admin")
	_, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq(slug, snapshot.String(), catalogAdminItems()))
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unavailable, code)
}

func TestCatalogAdminSaveOverridesCrossTenantTidDeniedHermetic(t *testing.T) {
	fx := newCatalogAdminFx(t)
	slugA := "tenant-a-slug"
	fx.seedTenant(slugA)
	slugB := "tenant-b-slug"
	fx.seedTenant(slugB)
	fx.grant(t, slugA, authz.Role("b2.org_admin"))

	// Assertion minted for tenant A, presented against tenant B's slug.
	assertion := mintTenantAssertion(t, fx.tids[slugA], slugA, "admin@catalog.example", "b2.org_admin")

	commit := &recordingCommit{outcome: catalog.Outcome{Accepted: true, SnapshotID: uuid.New()}}
	srv := fx.srv()
	srv.commit = commit.fn()
	srv.openTenantDB = lazyBunDB(t)

	_, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq(slugB, uuid.NewString(), catalogAdminItems()))
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
	require.Equal(t, "permission_denied: tenant-admin access denied", msg)
	require.False(t, commit.called, "the commit seam must never be reached for a cross-tenant caller")
}

// --- venue: pgtest 15432 only, never 5432 --------------------------------

const sanctionedCatalogAdminVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

func catalogAdminVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedCatalogAdminVenueDSN
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		t.Fatalf("venue DSN is not a parseable postgres URL")
	}
	if u.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", u.Port())
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", err)
		return "", false
	}
	return base, true
}

// setupCatalogAdminVenue creates a disposable per-package scratch
// database, applies the real migration pair (000001/000002/000004 for
// the registry, 000052/000053 for the catalogue substrate), creates one
// tenant schema per slug with the price_changes carrier, and inserts
// the active public.tenants rows. Returns the scratch DSN and a public
// handle for the Bun directory.
func setupCatalogAdminVenue(t *testing.T, ctx context.Context, pkg string, slugs ...string) (string, *bun.DB) {
	t.Helper()
	base, ok := catalogAdminVenueBaseDSN(t)
	if !ok {
		return "", nil
	}
	scratchDSN := testvenue.MustDropAndRecreate(t, base, pkg)
	scratchDSN += "&default_query_exec_mode=exec"

	admin, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	for _, name := range []string{
		"000001_init.up.sql",
		"000002_tenant_slug.up.sql",
		"000004_tenant_slug_notnull.up.sql",
		"000052_market_catalogue.up.sql",
		"000053_price_overrides_extend.up.sql",
	} {
		body, err := os.ReadFile("../../migrations/" + name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := admin.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
	}
	for _, slug := range slugs {
		schema := "tenant_" + slug
		if _, err := admin.ExecContext(ctx, fmt.Sprintf("CREATE SCHEMA %q", schema)); err != nil {
			t.Fatalf("create schema %s: %v", schema, err)
		}
		if _, err := admin.ExecContext(ctx, fmt.Sprintf(
			"CREATE TABLE %q.price_changes (LIKE tenant_template.price_changes INCLUDING ALL)", schema)); err != nil {
			t.Fatalf("create %s.price_changes: %v", schema, err)
		}
		if _, err := admin.ExecContext(ctx,
			`INSERT INTO public.tenants (subdomain, name, slug, schema_name, status, plan)
			 VALUES ($1, $2, $3, $4, 'active', 'starter')`,
			slug, "Venue "+slug, slug, schema); err != nil {
			t.Fatalf("insert tenants row %s: %v", slug, err)
		}
	}
	_ = admin.Close()

	publicDB, err := models.NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public handle: %v", err)
	}
	t.Cleanup(func() { _ = publicDB.Close() })
	return scratchDSN, publicDB
}

// venueIdentity wires the hermetic identity seams to the anchor and
// grants b2.org_admin in the slug's channel (resolved through the real
// Bun directory).
func venueIdentity(t *testing.T, ctx context.Context, fx *catalogAdminFx, directory *authz.BunTenantDirectory, anchor uuid.UUID, slug string) {
	t.Helper()
	ch, err := authz.ResolveTenantChannel(ctx, directory, slug)
	if err != nil {
		t.Fatalf("resolve channel for %s: %v", slug, err)
	}
	derived, err := authz.DeriveTenantUserID(anchor, ch)
	if err != nil {
		t.Fatalf("derive tenant user id: %v", err)
	}
	fx.ident.SeedTenantRolesForTest(ch, derived, authz.Role("b2.org_admin"))
}

func venueCount(t *testing.T, ctx context.Context, handle *bun.DB, query string, args ...any) int64 {
	t.Helper()
	var count int64
	if err := handle.NewRaw(query, args...).Scan(ctx, &count); err != nil {
		t.Fatalf("count query %q: %v", query, err)
	}
	return count
}

func TestCatalogAdminVenueHappyPathAndBinding(t *testing.T) {
	ctx := context.Background()
	scratchDSN, publicDB := setupCatalogAdminVenue(t, ctx, "catalog_admin_happy", "c2adone", "c2adtwo")
	if scratchDSN == "" {
		return
	}

	directory := authz.NewBunTenantDirectory(publicDB)
	fx := newCatalogAdminFx(t)
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@catalog.example")
	venueIdentity(t, ctx, fx, directory, fx.anchor, "c2adone")

	var tenantID uuid.UUID
	if err := publicDB.NewRaw(`SELECT id FROM public.tenants WHERE slug = 'c2adone'`).Scan(ctx, &tenantID); err != nil {
		t.Fatalf("read tenant id: %v", err)
	}

	srv := &CatalogAdminGRPCServer{
		DSN:                scratchDSN,
		AssertionDirectory: directory,
		AssertionIndexer:   &stubBlindIndexer{},
		AssertionAnchors:   fx.repo,
		AssertionRoles:     fx.repo,
	}

	snapshot := uuid.New()
	assertion := mintTenantAssertion(t, tenantID, "c2adone", "admin@catalog.example", "b2.org_admin")
	resp, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq("c2adone", snapshot.String(), catalogAdminItems()))
	if err != nil {
		t.Fatalf("SaveOverrides: %v", err)
	}
	if !resp.GetAccepted() {
		t.Fatalf("SaveOverrides refused: class=%q failed_rung=%q, want accept", resp.GetRefusalClass(), resp.GetFailedRung())
	}
	if resp.GetSnapshotId() != snapshot.String() {
		t.Fatalf("snapshot_id = %q, want %q", resp.GetSnapshotId(), snapshot)
	}
	if resp.GetPolicyVersion() != catalog.PolicyVersion {
		t.Fatalf("policy_version = %q, want %q", resp.GetPolicyVersion(), catalog.PolicyVersion)
	}
	if resp.GetRefusalClass() != "" {
		t.Fatalf("refusal_class = %q, want empty on accept", resp.GetRefusalClass())
	}

	// The batch landed in the CALLER-BOUND tenant schema and nowhere else.
	tenantOne, err := models.NewSchemaScopedDB(scratchDSN, "tenant_c2adone")
	if err != nil {
		t.Fatalf("open tenant_c2adone: %v", err)
	}
	defer func() { _ = tenantOne.Close() }()
	if got := venueCount(t, ctx, tenantOne, `SELECT count(*) FROM price_changes WHERE snapshot_id = ?`, snapshot); got != 4 {
		t.Fatalf("tenant_c2adone price_changes rows = %d, want 4", got)
	}
	if got := venueCount(t, ctx, publicDB, `SELECT count(*) FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot); got != 1 {
		t.Fatalf("mint_outbox rows for snapshot = %d, want exactly 1", got)
	}
	tenantTwo, err := models.NewSchemaScopedDB(scratchDSN, "tenant_c2adtwo")
	if err != nil {
		t.Fatalf("open tenant_c2adtwo: %v", err)
	}
	defer func() { _ = tenantTwo.Close() }()
	if got := venueCount(t, ctx, tenantTwo, `SELECT count(*) FROM price_changes`); got != 0 {
		t.Fatalf("tenant_c2adtwo price_changes rows = %d, want 0 (binding isolation)", got)
	}
}

func TestCatalogAdminVenueFloorEscalationCommitsNothing(t *testing.T) {
	ctx := context.Background()
	scratchDSN, publicDB := setupCatalogAdminVenue(t, ctx, "catalog_admin_floor", "c2afloor")
	if scratchDSN == "" {
		return
	}
	directory := authz.NewBunTenantDirectory(publicDB)
	fx := newCatalogAdminFx(t)
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@catalog.example")
	venueIdentity(t, ctx, fx, directory, fx.anchor, "c2afloor")

	var tenantID uuid.UUID
	if err := publicDB.NewRaw(`SELECT id FROM public.tenants WHERE slug = 'c2afloor'`).Scan(ctx, &tenantID); err != nil {
		t.Fatalf("read tenant id: %v", err)
	}
	srv := &CatalogAdminGRPCServer{
		DSN:                scratchDSN,
		AssertionDirectory: directory,
		AssertionIndexer:   &stubBlindIndexer{},
		AssertionAnchors:   fx.repo,
		AssertionRoles:     fx.repo,
	}
	items := []*catalogadminv1.OverrideItem{
		{RungKey: "consumer-pro", Interval: "month", UnitAmountMinor: 1499, Currency: "USD"}, // floor 1500
	}
	snapshot := uuid.New()
	assertion := mintTenantAssertion(t, tenantID, "c2afloor", "admin@catalog.example", "b2.org_admin")
	resp, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), catalogAdminSaveReq("c2afloor", snapshot.String(), items))
	if err != nil {
		t.Fatalf("SaveOverrides: %v", err)
	}
	if resp.GetAccepted() {
		t.Fatal("below-floor item accepted, want floor_escalation refusal")
	}
	if resp.GetRefusalClass() != catalog.RefusalFloorEscalation {
		t.Fatalf("refusal_class = %q, want floor_escalation", resp.GetRefusalClass())
	}
	if resp.GetFailedRung() != "consumer-pro" {
		t.Fatalf("failed_rung = %q, want consumer-pro", resp.GetFailedRung())
	}
	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_c2afloor")
	if err != nil {
		t.Fatalf("open tenant_c2afloor: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()
	if got := venueCount(t, ctx, tenantDB, `SELECT count(*) FROM price_changes WHERE snapshot_id = ?`, snapshot); got != 0 {
		t.Fatalf("price_changes rows after refusal = %d, want 0", got)
	}
	if got := venueCount(t, ctx, publicDB, `SELECT count(*) FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot); got != 0 {
		t.Fatalf("mint_outbox rows after refusal = %d, want 0", got)
	}
}

func TestCatalogAdminVenueSnapshotMismatchReCommit(t *testing.T) {
	ctx := context.Background()
	scratchDSN, publicDB := setupCatalogAdminVenue(t, ctx, "catalog_admin_recommit", "c2arecommit")
	if scratchDSN == "" {
		return
	}
	directory := authz.NewBunTenantDirectory(publicDB)
	fx := newCatalogAdminFx(t)
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@catalog.example")
	venueIdentity(t, ctx, fx, directory, fx.anchor, "c2arecommit")

	var tenantID uuid.UUID
	if err := publicDB.NewRaw(`SELECT id FROM public.tenants WHERE slug = 'c2arecommit'`).Scan(ctx, &tenantID); err != nil {
		t.Fatalf("read tenant id: %v", err)
	}
	srv := &CatalogAdminGRPCServer{
		DSN:                scratchDSN,
		AssertionDirectory: directory,
		AssertionIndexer:   &stubBlindIndexer{},
		AssertionAnchors:   fx.repo,
		AssertionRoles:     fx.repo,
	}
	snapshot := uuid.New()
	assertion := mintTenantAssertion(t, tenantID, "c2arecommit", "admin@catalog.example", "b2.org_admin")
	req := catalogAdminSaveReq("c2arecommit", snapshot.String(), catalogAdminItems())

	first, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), req)
	if err != nil {
		t.Fatalf("first SaveOverrides: %v", err)
	}
	if !first.GetAccepted() {
		t.Fatalf("first commit refused: class=%q", first.GetRefusalClass())
	}
	second, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertion), req)
	if err != nil {
		t.Fatalf("second SaveOverrides: %v", err)
	}
	if second.GetAccepted() {
		t.Fatal("re-commit of the same snapshot accepted, want snapshot_mismatch refusal")
	}
	if second.GetRefusalClass() != catalog.RefusalSnapshotMismatch {
		t.Fatalf("refusal_class = %q, want snapshot_mismatch", second.GetRefusalClass())
	}
	if second.GetFailedRung() != "" {
		t.Fatalf("failed_rung = %q, want empty for snapshot_mismatch", second.GetFailedRung())
	}
	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_c2arecommit")
	if err != nil {
		t.Fatalf("open tenant_c2arecommit: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()
	if got := venueCount(t, ctx, tenantDB, `SELECT count(*) FROM price_changes WHERE snapshot_id = ?`, snapshot); got != 4 {
		t.Fatalf("price_changes rows after re-commit refusal = %d, want the first commit's 4 (rollback)", got)
	}
	if got := venueCount(t, ctx, publicDB, `SELECT count(*) FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot); got != 1 {
		t.Fatalf("mint_outbox rows after re-commit refusal = %d, want 1", got)
	}
}

func TestCatalogAdminVenueCrossTenantRejected(t *testing.T) {
	ctx := context.Background()
	scratchDSN, publicDB := setupCatalogAdminVenue(t, ctx, "catalog_admin_xtenant", "c2atenanta", "c2atenantb")
	if scratchDSN == "" {
		return
	}
	directory := authz.NewBunTenantDirectory(publicDB)
	fx := newCatalogAdminFx(t)
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@catalog.example")
	venueIdentity(t, ctx, fx, directory, fx.anchor, "c2atenanta")
	venueIdentity(t, ctx, fx, directory, fx.anchor, "c2atenantb")

	idOf := func(slug string) uuid.UUID {
		var id uuid.UUID
		if err := publicDB.NewRaw(`SELECT id FROM public.tenants WHERE slug = ?`, slug).Scan(ctx, &id); err != nil {
			t.Fatalf("read tenant id %s: %v", slug, err)
		}
		return id
	}
	idA, idB := idOf("c2atenanta"), idOf("c2atenantb")

	srv := &CatalogAdminGRPCServer{
		DSN:                scratchDSN,
		AssertionDirectory: directory,
		AssertionIndexer:   &stubBlindIndexer{},
		AssertionAnchors:   fx.repo,
		AssertionRoles:     fx.repo,
	}
	snapshot := uuid.New()

	// (i) Assertion for A presented against B's slug → PermissionDenied,
	// before any write.
	assertionA := mintTenantAssertion(t, idA, "c2atenanta", "admin@catalog.example", "b2.org_admin")
	_, err := srv.SaveOverrides(catalogAdminAssertionCtx(assertionA), catalogAdminSaveReq("c2atenantb", snapshot.String(), catalogAdminItems()))
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	// (ii) Assertion naming A's tid but B's slug → PermissionDenied.
	mismatch := mintTenantAssertion(t, idB, "c2atenanta", "admin@catalog.example", "b2.org_admin")
	_, err = srv.SaveOverrides(catalogAdminAssertionCtx(mismatch), catalogAdminSaveReq("c2atenanta", snapshot.String(), catalogAdminItems()))
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	for _, schema := range []string{"tenant_c2atenanta", "tenant_c2atenantb"} {
		handle, err := models.NewSchemaScopedDB(scratchDSN, schema)
		if err != nil {
			t.Fatalf("open %s: %v", schema, err)
		}
		if got := venueCount(t, ctx, handle, `SELECT count(*) FROM price_changes`); got != 0 {
			t.Fatalf("%s price_changes rows = %d, want 0 after denied cross-tenant calls", schema, got)
		}
		_ = handle.Close()
	}
	if got := venueCount(t, ctx, publicDB, `SELECT count(*) FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot); got != 0 {
		t.Fatalf("mint_outbox rows = %d, want 0 after denied cross-tenant calls", got)
	}
}
