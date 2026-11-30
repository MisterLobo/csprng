package server

// ---------------------------------------------------------------------------
// TKT-106v — the DENY-PATH RECORD (the TKT-106u authz inventory's row C13).
//
// The record is what ADR-018b Deferred #3 requires: a denied-search
// counter, bucketed by tenant id and by the INTERNAL denial cause, written
// on every denial the authz gate returns.
//
// The row's own test-input premise is RE-ANCHORED (F6): the row says "a
// Search call the authz gate denies (a role that does not permit the
// search)", but the role half of ADR-018b:47 is DEFERRED and the gate
// today denies on the tenant-scope ASSERTION. The input is therefore the
// scope-mismatch denial — exactly as TKT-106y re-anchored the artefact's
// own C9 test away from its cross-tenant premise.
//
// THE TEST FAILS, NEVER SKIPS (ADR-018a P4): if the venue is unreachable
// the test calls t.Fatal. There is no skip path.
// ---------------------------------------------------------------------------

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/csprng/core/internal/authz"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/ranking"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// denyPathRecord is one recorded deny-path event: the verified tenant the
// search ran under and the INTERNAL cause the gate denied it for.
type denyPathRecord struct {
	tenantID string
	cause    string
}

// TestComposedSearchDenialWritesOneDenyPathAuditRecord is the artefact's
// C13 row's named test.
//
// INPUT — a Search whose validated tenant context names tenant A, while
// the tenant-scope resolution the composed handler uses is stubbed to
// resolve tenant B (a scope that is not the verified tenant's). The gate
// denies that with the scope-mismatch cause.
//
// EXPECTED — EXACTLY ONE deny-path record, carrying the VERIFIED tenant
// id and the SPECIFIC internal cause; and the caller-visible reason stays
// the single opaque value, so the cause is NOT readable from the
// response.
//
// MUTATION THAT TURNS IT RED — removing the deny-path write on the gate's
// denial branch leaves zero records, and the record-count assertion
// fails. A second write (a direct write beside the seam) leaves two, and
// the count assertion fails too.
//
// The venue is the sanctioned scratch Postgres at localhost:15432 (port
// 15432, never 5432). The test FAILS — never skips — when it is absent.
func TestComposedSearchDenialWritesOneDenyPathAuditRecord(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("CSPRNG_RLS_TEST_DATABASE_URL is not set; cannot run the deny-path record test")
	}

	ctx := context.Background()

	// Hard connection check — FAIL (not skip) when the venue is absent.
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open venue: %v", err)
	}
	defer sqldb.Close()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Fatalf("cannot reach the deny-path venue at 15432: %v", err)
	}

	// A real tenant on the venue, so the composed path is driven against
	// the tenant it claims to run under.
	admin := bun.NewDB(sqldb, pgdialect.New())
	slug := "denypath"
	tenantID := slug
	schema := "tenant_" + slug
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	_, err = admin.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS "`+schema+`"`)
	require.NoError(t, err)
	require.NoError(t, models.EnsureTenantSchema(ctx, admin, tenantID))

	opener := func(got string) (*bun.DB, error) {
		db, err := models.NewTenantDB(dsn, got)
		if err != nil {
			return nil, err
		}
		db.DB.SetMaxOpenConns(1)
		if _, err := db.Exec(fmt.Sprintf("SET search_path TO %s, public", schema)); err != nil {
			db.Close()
			return nil, err
		}
		return db, nil
	}

	// The verified tenant is tenant A; the directory answers with tenant
	// B, so the gate's scope assertion denies.
	tenantA := uuid.New()
	tenantB := uuid.New()

	var records []denyPathRecord
	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: tenantB, SchemaName: schema, Slug: slug}, nil
		},
		TenantDBOpener: opener,
		// The deny-path recorder is STUBBED to count records: the test
		// observes the RECORD, not the counter it feeds.
		DenyPathRecorder: func(_ context.Context, gotTenantID, cause string) {
			records = append(records, denyPathRecord{tenantID: gotTenantID, cause: cause})
		},
	}

	resp, err := srv.Search(tenantContext(tenantA.String()), reorderTestRequest())

	// The caller sees ONE opaque reason and nothing else.
	require.Error(t, err, "the gate must deny a scope that is not the verified tenant's")
	require.Nil(t, resp)
	require.Equal(t, codes.Unauthenticated, status.Code(err), "the denial code is unchanged")
	require.Equal(t, searchNotPermitted, status.Convert(err).Message(),
		"the caller-visible reason must be the single opaque value")
	require.NotContains(t, status.Convert(err).Message(), ranking.GateCauseScopeMismatch,
		"the internal cause must not be readable from the response")
	require.Equal(t, 0, embed.calls, "the gate must deny BEFORE the embed hop — P must not be called")

	// EXACTLY ONE deny-path record, carrying the verified tenant id and
	// the SPECIFIC internal cause.
	require.Len(t, records, 1, "exactly one deny-path record per gate denial")
	require.Equal(t, tenantA.String(), records[0].tenantID,
		"the record carries the VERIFIED tenant, never the resolved scope's")
	require.Equal(t, ranking.GateCauseScopeMismatch, records[0].cause,
		"the record carries the SPECIFIC internal cause")
}

// TestComposedSearchDenialWithNoRecorderIsANoOp proves the seam's nil
// convention: a nil deny-path recorder is a NO-OP — the denial still
// happens, the caller still sees the single opaque reason, and nothing
// panics.
func TestComposedSearchDenialWithNoRecorderIsANoOp(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()

	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: tenantB, SchemaName: "tenant_b", Slug: "b"}, nil
		},
		TenantDBOpener: failingTenantDBOpener,
	}

	resp, err := srv.Search(tenantContext(tenantA.String()), reorderTestRequest())

	require.Error(t, err)
	require.Nil(t, resp)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Equal(t, searchNotPermitted, status.Convert(err).Message())
	require.Equal(t, 0, embed.calls)
}

// TestDenyPathRecorderSeamCarriesTheInternalCauseOnly pins the shape of
// the record the seam is given: the verified tenant id and the gate's own
// cause, and NEVER the caller-visible reason.
func TestDenyPathRecorderSeamCarriesTheInternalCauseOnly(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()

	var got *denyPathRecord
	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: tenantB, SchemaName: "tenant_b", Slug: "b"}, nil
		},
		TenantDBOpener: failingTenantDBOpener,
		DenyPathRecorder: func(_ context.Context, tenantID, cause string) {
			got = &denyPathRecord{tenantID: tenantID, cause: cause}
		},
	}

	_, err := srv.Search(tenantContext(tenantA.String()), reorderTestRequest())
	require.Error(t, err)

	require.NotNil(t, got, "the seam must be called on the gate's deny branch")
	require.Equal(t, tenantA.String(), got.tenantID)
	require.Equal(t, ranking.GateCauseScopeMismatch, got.cause)
	require.NotEqual(t, searchNotPermitted, got.cause,
		"the record carries the internal cause, never the caller-visible reason")
}

// TestSearchDenyPathRecordIsWrittenOnceForOneDenial proves the record is
// written ONCE per denial and not once per search: two denied searches
// write two records, and the counter the record feeds sees both.
//
// It is the COUNT that is asserted, not the absence of an error.
func TestSearchDenyPathRecordIsWrittenOnceForOneDenial(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()

	var records []denyPathRecord
	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: tenantB, SchemaName: "tenant_b", Slug: "b"}, nil
		},
		TenantDBOpener: failingTenantDBOpener,
		DenyPathRecorder: func(_ context.Context, tenantID, cause string) {
			records = append(records, denyPathRecord{tenantID: tenantID, cause: cause})
		},
	}

	for i := 0; i < 2; i++ {
		_, err := srv.Search(tenantContext(tenantA.String()), reorderTestRequest())
		require.Error(t, err)
	}

	require.Len(t, records, 2, "one record per denial — two denials write two records")
	for _, record := range records {
		require.Equal(t, tenantA.String(), record.tenantID)
		require.Equal(t, ranking.GateCauseScopeMismatch, record.cause)
	}
}

// The composed handler must still deny an UNREADABLE request fact with
// the gate's own cause — the record's cause vocabulary is the gate's, so
// a request the gate cannot read is recorded under its own cause and not
// under the scope mismatch.
func TestComposedSearchDenialWithoutEnvelopeRecordsTheGatesCause(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()

	var records []denyPathRecord
	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: tenantB, SchemaName: "tenant_b", Slug: "b"}, nil
		},
		TenantDBOpener: failingTenantDBOpener,
		DenyPathRecorder: func(_ context.Context, tenantID, cause string) {
			records = append(records, denyPathRecord{tenantID: tenantID, cause: cause})
		},
	}

	// No envelope: the gate cannot read the request fact, so it denies
	// with its OWN cause — before the scope assertion is even reached.
	_, err := srv.Search(tenantContext(tenantA.String()), &searchv1.SearchRequest{TopN: 10})
	require.Error(t, err)
	require.Equal(t, searchNotPermitted, status.Convert(err).Message())

	require.Len(t, records, 1)
	require.Equal(t, ranking.GateCauseUnreadableRequest, records[0].cause)
	require.Equal(t, tenantA.String(), records[0].tenantID)
}
