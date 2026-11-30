package server

// ---------------------------------------------------------------------------
// TKT-106y — the ADR-018b G-side reorder: the authz gate, the G→P embed
// client, the deadline, the degraded path and the bearer forwarding.
//
// These tests are HERMETIC: no database, no network, no P. The P side is a
// stub implementing searchv1.EmbeddingServiceClient, which is what makes
// "the P stub is invoked ZERO times" and "the forwarded authorization
// value is byte-identical to the presented bearer" observable.
//
// Every negative here FAILS: there is no skip path, and every assertion
// is on an observed value (an invocation count, a recorded header, a
// recorded deadline, a status code, a message), never on the absence of
// an error.
// ---------------------------------------------------------------------------

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/enrich"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/ranking"
	"github.com/csprng/core/internal/schedule"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

// stubEmbeddingClient is the P stub. It counts its invocations, records
// the OUTGOING metadata it was called with, the deadline it was called
// under, and the envelope it was asked to embed — and it answers with a
// canned response or a canned error.
type stubEmbeddingClient struct {
	// calls counts EmbedQuery invocations. The gate's deny path asserts
	// it is ZERO: a denial that still called P is not a denial.
	calls int

	// gotAuthorization is the `authorization` metadata the hop carried.
	gotAuthorization []string
	// gotEnvelope is the envelope the hop asked P to embed.
	gotEnvelope *searchv1.StructuredEnvelope
	// gotHasDeadline / gotDeadline record the deadline the hop applied.
	gotHasDeadline bool
	gotDeadline    time.Time

	// err is the canned failure. When it is set the stub fails the call.
	err error
	// embedding / modelVersion are the canned response.
	embedding    []float32
	modelVersion string
}

func (c *stubEmbeddingClient) EmbedQuery(ctx context.Context, in *searchv1.EmbedQueryRequest, _ ...grpc.CallOption) (*searchv1.EmbedQueryResponse, error) {
	c.calls++
	c.gotEnvelope = in.GetEnvelope()
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		c.gotAuthorization = md.Get(grpcAuthorizationMDKey)
	}
	if deadline, ok := ctx.Deadline(); ok {
		c.gotHasDeadline = true
		c.gotDeadline = deadline
	}
	if c.err != nil {
		return nil, c.err
	}
	return &searchv1.EmbedQueryResponse{
		Embedding:    c.embedding,
		ModelVersion: c.modelVersion,
	}, nil
}

// newStubEmbeddingClient returns a P stub that answers with a usable
// 768-dim embedding and a model stamp.
func newStubEmbeddingClient() *stubEmbeddingClient {
	return &stubEmbeddingClient{
		embedding:    make([]float32, EmbeddingDimension),
		modelVersion: "bge-base-en-v1.5@stub",
	}
}

// matchingScopeResolver returns a scope resolver that resolves EVERY
// tenant id to its own scope — the "the directory agrees with the
// verified tenant" fixture.
func matchingScopeResolver() func(ctx context.Context, tenantID string) (authz.TenantResolution, error) {
	return func(_ context.Context, tenantID string) (authz.TenantResolution, error) {
		id, err := uuid.Parse(tenantID)
		if err != nil {
			return authz.TenantResolution{}, fmt.Errorf("resolve tenant by ID: %w", err)
		}
		return authz.TenantResolution{ID: id, SchemaName: "tenant_" + tenantID, Slug: "slug"}, nil
	}
}

// reorderTestRequest is the request the composed path is driven with.
func reorderTestRequest() *searchv1.SearchRequest {
	return &searchv1.SearchRequest{
		Envelope: &searchv1.StructuredEnvelope{
			ServiceType: "math_tutoring",
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:     make([]float32, EmbeddingDimension),
		ModelVersion:  "bge-base-en-v1.5",
		TopN:          10,
		RubricVersion: "rubric-v1",
	}
}

// tenantContext returns a verified tenant context for the given tenant.
func tenantContext(tenantID string) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "user-1",
		TenantID: tenantID,
	})
}

// failingTenantDBOpener is the hermetic tenant handle: it always fails,
// so the composed path never reaches a live database.
func failingTenantDBOpener(string) (*bun.DB, error) {
	return nil, fmt.Errorf("no database available")
}

// ---------------------------------------------------------------------------
// AC3 — the gate denies a scope that is not the verified tenant's, BEFORE
// the embed hop.
// ---------------------------------------------------------------------------

// TestComposedSearchAuthzGateDeniesTenantScopeMismatch is the artefact's
// C9 row, re-anchored by ADR-018b Amendment 2 (2026-10-20) onto the
// gate's SCOPE ASSERTION.
//
// INPUT — a Search whose validated tenant context names tenant A, while
// the tenant-scope resolution the composed handler uses is stubbed to
// resolve tenant B (a scope that is not the verified tenant's).
//
// EXPECTED DENY — the gate denies BEFORE the embed hop (the P stub is
// invoked ZERO times), and the caller-visible reason is the single
// opaque value `search not permitted`.
//
// MUTATION THAT TURNS IT RED — short-circuiting the gate (returning the
// allow decision before the scope assertion is evaluated) lets the search
// proceed and the P stub is invoked; the invocation-count assertion
// fails. So is a resolver that returns the verified tenant's own scope:
// the search then proceeds to the embed hop.
func TestComposedSearchAuthzGateDeniesTenantScopeMismatch(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()

	embed := newStubEmbeddingClient()
	dbOpens := 0
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		// The scope resolution answers with TENANT B while the verified
		// context names tenant A.
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: tenantB, SchemaName: "tenant_b", Slug: "b"}, nil
		},
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			dbOpens++
			return failingTenantDBOpener(tenantID)
		},
	}

	resp, err := srv.Search(tenantContext(tenantA.String()), reorderTestRequest())

	require.Error(t, err, "the gate must deny a scope that is not the verified tenant's")
	require.Nil(t, resp)
	require.Equal(t, codes.Unauthenticated, status.Code(err), "the denial code is unchanged")
	require.Equal(t, searchNotPermitted, status.Convert(err).Message(),
		"the caller-visible reason must be the single opaque value")
	require.Equal(t, 0, embed.calls, "the gate must deny BEFORE the embed hop — P must not be called")
	require.Equal(t, 0, dbOpens, "the gate must deny before the tenant handle is opened")
}

// ---------------------------------------------------------------------------
// AC4 — the configured G→P deadline is within the ceiling.
// ---------------------------------------------------------------------------

// TestEmbedQueryDeadlineWithinCeiling proves the G→P hop carries an
// explicit deadline and that the effective deadline never exceeds the
// 500 ms ceiling TKT-106t pinned.
//
// The assertion is on the deadline the P STUB SAW, not on a constant:
// a hop with no deadline at all fails it, and so does a hop whose
// deadline was configured above the ceiling.
func TestEmbedQueryDeadlineWithinCeiling(t *testing.T) {
	tenantID := uuid.New().String()

	t.Run("pinned default", func(t *testing.T) {
		embed := newStubEmbeddingClient()
		srv := &SemanticRetrievalGRPCServer{
			EmbeddingClient: embed,
			ScopeResolver:   matchingScopeResolver(),
			TenantDBOpener:  failingTenantDBOpener,
		}

		// The search itself fails later (Stage 4's ANN has no database);
		// the embed hop has already run by then, which is what this
		// test observes.
		_, _ = srv.Search(tenantContext(tenantID), reorderTestRequest())

		require.Equal(t, 1, embed.calls, "the embed hop must have run")
		require.True(t, embed.gotHasDeadline, "the G→P call must carry an explicit deadline")
		remaining := time.Until(embed.gotDeadline)
		require.Positive(t, remaining, "the deadline must be in the future")
		require.LessOrEqual(t, remaining, MaxEmbedQueryDeadline,
			"the G→P deadline must not exceed the %s ceiling", MaxEmbedQueryDeadline)
		require.Equal(t, DefaultEmbedQueryDeadline, srv.embedQueryDeadline(),
			"the pinned deadline value must be the configured default")
		require.LessOrEqual(t, DefaultEmbedQueryDeadline, MaxEmbedQueryDeadline)
	})

	t.Run("configured above the ceiling is clamped", func(t *testing.T) {
		embed := newStubEmbeddingClient()
		srv := &SemanticRetrievalGRPCServer{
			EmbeddingClient:    embed,
			ScopeResolver:      matchingScopeResolver(),
			TenantDBOpener:     failingTenantDBOpener,
			EmbedQueryDeadline: 5 * time.Second,
		}

		_, _ = srv.Search(tenantContext(tenantID), reorderTestRequest())

		require.Equal(t, 1, embed.calls)
		require.True(t, embed.gotHasDeadline)
		require.LessOrEqual(t, time.Until(embed.gotDeadline), MaxEmbedQueryDeadline,
			"a configured deadline above the ceiling must be clamped, never honoured")
		require.Equal(t, MaxEmbedQueryDeadline, srv.embedQueryDeadline())
	})
}

// ---------------------------------------------------------------------------
// AC6 — the degraded path, on BOTH degraded causes.
// ---------------------------------------------------------------------------

// TestSearchDegradesWhenEmbeddingUnavailable proves the G→P failure
// path: an EMPTY ranked set, degraded=true, and a notice that NAMES the
// degradation.
//
// Both causes of the hop's failure are covered — P unreachable and the
// deadline expiring — because they are the two the ADR names ("too slow
// or absent").
//
// The notice assertion is a PROPERTY, not a copy: the consumer-facing
// wording is product's (TKT-098 glossary), so the test requires that the
// notice names the embedding degradation rather than pinning a string.
// A generic placeholder ("results may be incomplete") fails it.
func TestSearchDegradesWhenEmbeddingUnavailable(t *testing.T) {
	tenantID := uuid.New().String()

	cases := []struct {
		name string
		err  error
	}{
		{"unavailable", status.Error(codes.Unavailable, "embedding service is down")},
		{"deadline expired", status.Error(codes.DeadlineExceeded, "context deadline exceeded")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			embed := newStubEmbeddingClient()
			embed.err = tc.err
			srv := &SemanticRetrievalGRPCServer{
				EmbeddingClient: embed,
				ScopeResolver:   matchingScopeResolver(),
				TenantDBOpener:  failingTenantDBOpener,
			}

			resp, err := srv.Search(tenantContext(tenantID), reorderTestRequest())

			// A degraded search is a RESULT, not an error: the consumer
			// gets an empty set with a notice, never a failure.
			require.NoError(t, err, "a degraded search must not fail the request")
			require.NotNil(t, resp)
			require.True(t, resp.Degraded, "the response must be flagged degraded")
			require.Empty(t, resp.Ranked, "a degraded search returns an empty ranked set")
			require.Zero(t, resp.CandidateCountIn)
			require.Zero(t, resp.CandidateCountOut)
			require.NotEmpty(t, resp.Notice, "a degraded search must carry a notice")

			notice := strings.ToLower(resp.Notice)
			require.Contains(t, notice, "embedding", "the notice must name the embedding hop")
			require.True(t,
				strings.Contains(notice, "unavailable") || strings.Contains(notice, "timed out"),
				"the notice must say the embedding hop was unavailable or timed out, got %q", resp.Notice)
		})
	}
}

// TestSearchDegradesWhenAvailabilityDegraded proves the SECOND degraded
// cause: the AVAILABILITY stage's own degradation.
//
// `degraded` and `notice` are carried from the availability stage
// (result.Availability.Degraded / result.Availability.Notice), so this
// test drives the REAL availability stage — over a store with no
// database, which is exactly the shape that degrades — and then maps its
// report through the composed response mapping.
//
// The availability stage is reached only after a successful ANN read,
// which needs a live tenant database; what this test pins is the
// MAPPING — the code that carries the pair — and it pins it against the
// real stage's own report rather than a hand-written one.
func TestSearchDegradesWhenAvailabilityDegraded(t *testing.T) {
	candidates := []*searchv1.Candidate{{ProviderId: uuid.New().String(), Score: 0.9}}

	// The real availability stage, degraded: a store with no database
	// fails closed on use and the engine reports the degradation.
	engine := schedule.NewEngine(availability.NewBunStore(nil, nil))
	filtered, err := engine.Filter(context.Background(), candidates,
		time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 10, 5, 11, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.True(t, filtered.Degraded, "the availability stage must have degraded")
	require.NotEmpty(t, filtered.Notice, "the availability stage must report why it degraded")

	result := &pipeline.Result{
		Retrieval:    &searchv1.RetrieveResponse{Candidates: candidates},
		Availability: filtered,
		Enrichment:   &enrich.Result{},
		Ranking:      &ranking.Result{},
	}

	resp := buildSearchResponse(result)

	require.True(t, resp.Degraded, "the availability stage's degradation must be carried")
	require.NotEmpty(t, resp.Notice, "the degradation must carry a notice")
	require.Contains(t, strings.ToLower(resp.Notice), "schedule",
		"the notice must name the degradation the availability stage reported, got %q", resp.Notice)

	// The stage degraded WITHOUT saying why: the response still carries
	// a notice, and that notice names the availability degradation
	// rather than being a generic placeholder.
	withoutNotice := buildSearchResponse(&pipeline.Result{
		Retrieval:    &searchv1.RetrieveResponse{Candidates: candidates},
		Availability: &schedule.FilterResult{Candidates: candidates, Degraded: true},
		Enrichment:   &enrich.Result{},
		Ranking:      &ranking.Result{},
	})
	require.True(t, withoutNotice.Degraded)
	require.NotEmpty(t, withoutNotice.Notice)
	require.Contains(t, strings.ToLower(withoutNotice.Notice), "availability",
		"a degradation without a stage notice must still name the availability degradation")

	// The NOT-degraded case: the availability stage's ordinary "no
	// matching slots" notice is not a degradation and must not be
	// surfaced as one (the notice is non-empty exactly when degraded).
	notDegraded := buildSearchResponse(&pipeline.Result{
		Retrieval:    &searchv1.RetrieveResponse{Candidates: candidates},
		Availability: &schedule.FilterResult{Notice: "no matching slots found for the requested time window"},
		Enrichment:   &enrich.Result{},
		Ranking:      &ranking.Result{},
	})
	require.False(t, notDegraded.Degraded)
	require.Empty(t, notDegraded.Notice, "a non-degraded search carries no notice")
}

// ---------------------------------------------------------------------------
// AC9 — every denial on the composed path is INDISTINGUISHABLE.
// ---------------------------------------------------------------------------

// TestSearchDenyResponsesAreIndistinguishableAcrossCauses is the
// artefact's C11 row, extended by the ticket to FOUR causes:
//
//	(a) no bearer at all;
//	(b) a bearer whose claims ValidateClaims rejects;
//	(c) a call whose tenant context is absent;
//	(d) the authz gate's denial (the scope is not the verified tenant's).
//
// All four must return the SAME status code (codes.Unauthenticated) and
// a BYTE-IDENTICAL caller-visible message — the single opaque literal
// `search not permitted` (ADR-018b:47). The cause is distinguishable
// only in the internal log.
func TestSearchDenyResponsesAreIndistinguishableAcrossCauses(t *testing.T) {
	tenantID := uuid.New().String()

	// (a) and (b) go through the interceptor, which is the only place a
	// bearer is authenticated.
	interceptor := NewJWTClaimsTenantInterceptor(newJWTTestConfig())
	denyThroughInterceptor := func(t *testing.T, ctx context.Context) error {
		t.Helper()
		invocations := 0
		_, err := interceptor(ctx, &searchv1.SearchRequest{},
			&grpc.UnaryServerInfo{FullMethod: searchv1.SemanticRetrieval_Search_FullMethodName},
			func(context.Context, any) (any, error) {
				invocations++
				return &searchv1.SearchResponse{}, nil
			})
		require.Error(t, err)
		require.Equal(t, 0, invocations, "a denial must not reach the handler")
		return err
	}

	// (b) a structurally valid token signed with a key the validator
	// does not trust.
	badSignature, err := authz.MintClaims(authz.Claims{
		Subject:  uuid.New().String(),
		TenantID: tenantID,
		Roles:    []string{string(authz.RoleOrgAdmin)},
		Issuer:   testJWTIssuer,
		Audience: []string{testJWTAudience},
		Expiry:   time.Now().Add(time.Hour).Unix(),
		IssuedAt: time.Now().Unix(),
		Kid:      "test-kid",
	}, []byte("not-the-test-secret"))
	require.NoError(t, err, "mint the bad-signature fixture")

	// (c) and (d) go through the handler itself: (c) is reachable only
	// by calling the handler without the interceptor.
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: newStubEmbeddingClient(),
		// The scope resolution answers with a DIFFERENT tenant than the
		// verified one — the gate's denial.
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: uuid.New(), SchemaName: "tenant_other", Slug: "other"}, nil
		},
		TenantDBOpener: failingTenantDBOpener,
	}

	causes := []struct {
		name string
		err  error
	}{
		{"no bearer", denyThroughInterceptor(t, context.Background())},
		{"rejected claims", denyThroughInterceptor(t, metadata.NewIncomingContext(
			context.Background(), metadata.Pairs(grpcAuthorizationMDKey, "Bearer "+badSignature)))},
		{"absent tenant context", func() error {
			resp, err := srv.Search(context.Background(), reorderTestRequest())
			require.Nil(t, resp)
			return err
		}()},
		{"gate denial", func() error {
			resp, err := srv.Search(tenantContext(tenantID), reorderTestRequest())
			require.Nil(t, resp)
			return err
		}()},
	}

	require.Len(t, causes, 4, "all four denial causes must be exercised")

	var firstMessage string
	for _, cause := range causes {
		require.Error(t, cause.err, "cause %q must deny", cause.name)
		require.Equal(t, codes.Unauthenticated, status.Code(cause.err),
			"cause %q must return the same status code", cause.name)
		message := status.Convert(cause.err).Message()
		if firstMessage == "" {
			firstMessage = message
			require.Equal(t, searchNotPermitted, message,
				"the caller-visible reason must be the single opaque value")
			continue
		}
		require.Equal(t, firstMessage, message,
			"cause %q must return a byte-identical caller-visible reason", cause.name)
	}
}

// ---------------------------------------------------------------------------
// AC10 — the bearer is forwarded VERBATIM.
// ---------------------------------------------------------------------------

// TestComposedSearchForwardsBearerVerbatimToEmbeddingService proves the
// forwarding act: the `authorization` metadata G attaches to the P dial
// is BYTE-IDENTICAL to the bearer the caller presented — never
// re-encoded, never re-derived.
//
// The bearer is the tenant assertion G forwards (the request body
// carries no tenant field), and P validates it independently.
func TestComposedSearchForwardsBearerVerbatimToEmbeddingService(t *testing.T) {
	tenantID := uuid.New().String()

	// A bearer whose bytes are not canonicalised by anything: mixed
	// case, digits, '-', '_' and '.', which a re-encoding (base64
	// round-trip, URL-decoding, trimming) would change.
	const bearer = "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.T3-Original_Payload.Signature=="

	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		ScopeResolver:   matchingScopeResolver(),
		TenantDBOpener:  failingTenantDBOpener,
	}

	ctx := metadata.NewIncomingContext(
		tenantContext(tenantID),
		metadata.Pairs(grpcAuthorizationMDKey, bearer),
	)

	_, _ = srv.Search(ctx, reorderTestRequest())

	require.Equal(t, 1, embed.calls, "the embed hop must have run")
	require.Len(t, embed.gotAuthorization, 1, "exactly one authorization value must be forwarded")
	require.Equal(t, []byte(bearer), []byte(embed.gotAuthorization[0]),
		"the forwarded authorization value must be byte-identical to the presented bearer")
	require.Equal(t, bearer, embed.gotAuthorization[0])
	require.Equal(t, reorderTestRequest().GetEnvelope().GetServiceType(),
		embed.gotEnvelope.GetServiceType(),
		"the hop must carry the structured envelope")
}

// ---------------------------------------------------------------------------
// TKT-281's condition F1 — the rate-limit charge seam is ordered BEFORE
// the authz gate.
// ---------------------------------------------------------------------------

// TestComposedSearchChargesRateLimitBeforeAuthzGate proves the ordering
// obligation TKT-281's condition F1 states: the charge must land BEFORE
// the gate, because a charge placed after the gate makes every denied
// probe free.
//
// The charge is TKT-281's to implement; this ticket only exposes the
// seam. What is pinned here is that the seam is CONSULTED on a request
// the gate then denies — i.e. a denied probe is still charged.
func TestComposedSearchChargesRateLimitBeforeAuthzGate(t *testing.T) {
	tenantID := uuid.New().String()

	charges := 0
	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		RateLimitCharge: func(_ context.Context, tc authz.TenantContext) error {
			charges++
			require.Equal(t, tenantID, tc.TenantID, "the charge is taken on the verified identity")
			return nil
		},
		ScopeResolver: func(_ context.Context, _ string) (authz.TenantResolution, error) {
			return authz.TenantResolution{ID: uuid.New(), SchemaName: "tenant_other", Slug: "other"}, nil
		},
		TenantDBOpener: failingTenantDBOpener,
	}

	resp, err := srv.Search(tenantContext(tenantID), reorderTestRequest())
	require.Error(t, err)
	require.Nil(t, resp)
	require.Equal(t, 1, charges, "the rate-limit seam must be consulted before the gate denies")
	require.Equal(t, 0, embed.calls, "the gate still denies before the embed hop")
}
