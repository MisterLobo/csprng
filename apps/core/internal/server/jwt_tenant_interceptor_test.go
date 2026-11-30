package server

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/db"
	availv1 "github.com/csprng/core/internal/grpc/pb/csprng/availability/v1"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// ---------------------------------------------------------------------------
// TKT-106s — gRPC JWT claims tenant interceptor.
//
// Shape of these tests: they exercise the interceptor through the SAME
// grpc.ChainUnaryInterceptor(...) sequence production wires at
// server.go:825 (recovery → slug → JWT claims), served over an
// in-memory bufconn listener. RunWithDeps itself is never invoked: it
// binds listeners and serves until ctx cancel, so it "is not directly
// callable from a test" (auth_grpc_composition_test.go:16). Composing
// the same chain directly over bufconn is what keeps the bars
// infra-free — no port, no database, no credential — while still
// proving the interceptor ORDER, which is the property that keeps
// recovery first and the enrollment slug interceptor in place.
//
// The method under test is invoked with the GENERATED client stub, so
// the full-method name on the wire is
// searchv1.SemanticRetrieval_Search_FullMethodName, never a string
// this file typed.
// ---------------------------------------------------------------------------

// probeSearchServer stands in for the real SemanticRetrievalGRPCServer.
// Only Search is live; the other three methods come from the
// Unimplemented embed, which is the production service's own shape
// (semantic_retrieval_grpc.go registers a server satisfying this
// interface too). Everything it records is read by the assertions
// after the RPC returns.
type probeSearchServer struct {
	searchv1.UnimplementedSemanticRetrievalServer

	// invocations counts Search handler entries. The denial bars
	// assert it is ZERO — a green result that merely echoes an error
	// while still calling the handler does not satisfy them.
	invocations int

	// The same two counters for Retrieve, the sample NON-enforced
	// method: they exist so the pass-through leg can prove the
	// interceptor leaves an unenforced RPC alone instead of
	// intercepting it.
	retrieveInvocations int

	// observed context state, captured at handler entry.
	authzSeen   bool
	authzTC     *authz.TenantContext
	rlsSeen     bool
	rlsTenantID uuid.UUID
	rlsB1Admin  bool

	// the same, for the non-enforced method.
	retrieveAuthzSeen bool
	retrieveRLSSeen   bool
}

func (p *probeSearchServer) Search(ctx context.Context, _ *searchv1.SearchRequest) (*searchv1.SearchResponse, error) {
	p.invocations++
	tc, ok := authz.TenantContextFrom(ctx)
	p.authzSeen, p.authzTC = ok, tc
	p.rlsTenantID, p.rlsSeen = db.TenantIDFromContext(ctx)
	p.rlsB1Admin, _ = db.IsB1AdminFromContext(ctx)
	return &searchv1.SearchResponse{}, nil
}

func (p *probeSearchServer) Retrieve(ctx context.Context, _ *searchv1.RetrieveRequest) (*searchv1.RetrieveResponse, error) {
	p.retrieveInvocations++
	_, p.retrieveAuthzSeen = authz.TenantContextFrom(ctx)
	_, p.retrieveRLSSeen = db.TenantIDFromContext(ctx)
	return &searchv1.RetrieveResponse{}, nil
}

// newJWTTestConfig mirrors PRODUCTION config shape rather than the
// Fiber test fixture's: ExpectedIssuer stays empty (newAuthService
// leaves it empty on purpose, server.go:414-418) so the allowlist is
// the single issuer enforcement point, exactly as in the production
// caller at server.go:825.
func newJWTTestConfig() JWTClaimsInterceptorConfig {
	return JWTClaimsInterceptorConfig{
		Validate: authz.ValidateConfig{
			ExpectedAudience: testJWTAudience,
			Secret:           []byte(testJWTSecret),
		},
		AllowedIssuers: []string{testJWTIssuer},
		Denied:         func(string) bool { return false },
		Enforced:       NewSearchEnforcedMethodSet(),
	}
}

// newJWTSearchClient stands up the production unary chain over a
// bufconn listener and returns a client for the generated
// SemanticRetrieval stub, plus the probe behind it.
//
// CSPRNG_DEFAULT_APP_SLUG is forced EMPTY so NewTenantContextInterceptor
// is a no-op (tenant_interceptor.go:26-29) — the point of these tests
// is that the JWT alone supplies the tenant, with no slug env and no
// gateway tenant header.
func newJWTSearchClient(t *testing.T, interceptor grpc.UnaryServerInterceptor) (searchv1.SemanticRetrievalClient, *probeSearchServer) {
	t.Helper()
	t.Setenv("CSPRNG_DEFAULT_APP_SLUG", "")

	probe := &probeSearchServer{}
	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer(grpc.ChainUnaryInterceptor(
		UnaryRecoveryInterceptor(),
		NewTenantContextInterceptor(nil),
		interceptor,
	))
	searchv1.RegisterSemanticRetrievalServer(srv, probe)
	go func() { _ = srv.Serve(lis) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err, "dial bufconn")

	t.Cleanup(func() {
		_ = conn.Close()
		srv.Stop()
		_ = lis.Close()
	})
	return searchv1.NewSemanticRetrievalClient(conn), probe
}

// withBearer attaches the authorization metadata the way an upstream
// hop does. The key is written in canonical lowercase because gRPC
// lowercases metadata keys anyway; the interceptor must read it from
// either spelling.
func withBearer(ctx context.Context, value string) context.Context {
	if value == "" {
		return metadata.NewOutgoingContext(ctx, metadata.MD{})
	}
	return metadata.AppendToOutgoingContext(ctx, grpcAuthorizationMDKey, value)
}

// ---------------------------------------------------------------------------
// AC1 — success path through the production chain.
// ---------------------------------------------------------------------------

func TestJWTClaimsTenantInterceptorSearchSucceeds(t *testing.T) {
	client, probe := newJWTSearchClient(t, NewJWTClaimsTenantInterceptor(newJWTTestConfig()))

	tenantID := uuid.New()
	token := mintTestJWT(t, authz.Claims{
		Subject:  uuid.New().String(),
		TenantID: tenantID.String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
	})

	resp, err := client.Search(withBearer(context.Background(), "Bearer "+token), &searchv1.SearchRequest{})
	require.NoError(t, err, "a valid Core bearer must reach the handler; Unauthenticated here is the defect this ticket fixes")
	require.NotNil(t, resp)

	require.Equal(t, 1, probe.invocations, "the handler must have been invoked exactly once")
	require.True(t, probe.authzSeen, "authz tenant context must be present on the success path")
	require.Equal(t, tenantID.String(), probe.authzTC.TenantID)
	require.True(t, probe.rlsSeen, "db/RLS tenant context must be present on the success path")
	require.Equal(t, tenantID, probe.rlsTenantID)
}

// ---------------------------------------------------------------------------
// AC2 — denial cases. Each one asserts BOTH the code and that the
// handler never ran.
// ---------------------------------------------------------------------------

func TestJWTClaimsTenantInterceptorDenies(t *testing.T) {
	valid := mintTestJWT(t, authz.Claims{
		Subject:  uuid.New().String(),
		TenantID: uuid.New().String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
	})
	// Structurally valid, signed with a key the validator does not
	// trust — the signature check is what must reject it.
	badSig, err := authz.MintClaims(authz.Claims{
		Subject:  uuid.New().String(),
		TenantID: uuid.New().String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
		Issuer:   testJWTIssuer,
		Audience: []string{testJWTAudience},
		Expiry:   time.Now().Add(time.Hour).Unix(),
		IssuedAt: time.Now().Unix(),
		Kid:      "test-kid",
	}, []byte("not-the-test-secret"), nil)
	require.NoError(t, err, "mint bad-signature fixture")

	cases := []struct {
		name   string
		header string
	}{
		{"absent", ""},
		// The key is present but its value is blank — a different
		// "client sent nothing" shape from an absent key.
		{"absent-blank-value", " "},
		{"malformed-no-scheme", "not-a-bearer"},
		{"malformed-wrong-scheme", "Basic " + valid},
		{"malformed-empty-token", "Bearer "},
		{"malformed-blank-token", "Bearer    "},
		{"bad-signature", "Bearer " + badSig},
		{"expired", "Bearer " + mintTestJWT(t, authz.Claims{
			Subject:  uuid.New().String(),
			TenantID: uuid.New().String(),
			Roles:    []string{string(authz.RoleOrgAdmin)},
			Expiry:   time.Now().Add(-time.Hour).Unix(),
			IssuedAt: time.Now().Add(-2 * time.Hour).Unix(),
		})},
		{"denylisted", "Bearer " + valid},
		// Signed correctly by the trusted key, but issued by an
		// issuer that is not on the allowlist — ValidateClaims has no
		// ExpectedIssuer to catch it, so the allowlist is the only
		// enforcement point and step 4 must deny.
		{"untrusted-issuer", "Bearer " + mintTestJWT(t, authz.Claims{
			Subject:  uuid.New().String(),
			TenantID: uuid.New().String(),
			Roles:    []string{string(authz.RoleOrgAdmin)},
			Issuer:   "some-other-issuer",
		})},
		// A signed token whose tenant_id claim is not a UUID.
		// ValidateClaims only checks PRESENCE, not shape, so this
		// reaches step 8 and must deny there rather than hand a
		// garbage tenant to RLS.
		{"unparseable-tenant-id", "Bearer " + mintTestJWT(t, authz.Claims{
			Subject:  uuid.New().String(),
			TenantID: "not-a-uuid",
			Roles:    []string{string(authz.RoleOrgAdmin)},
		})},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := newJWTTestConfig()
			if tc.name == "denylisted" {
				// The denylist fast path: denied before crypto.
				cfg.Denied = func(string) bool { return true }
			}
			client, probe := newJWTSearchClient(t, NewJWTClaimsTenantInterceptor(cfg))

			_, err := client.Search(withBearer(context.Background(), tc.header), &searchv1.SearchRequest{})
			require.Error(t, err)
			require.Equal(t, codes.Unauthenticated, status.Code(err), "denial code")
			require.Equal(t, 0, probe.invocations, "the handler must NOT be invoked on a denial — the interceptor returns before handler")
		})
	}
}

// ---------------------------------------------------------------------------
// AC3 — a non-B1 role with no tenant_id is denied.
// ---------------------------------------------------------------------------

func TestJWTClaimsTenantInterceptorMissingTenantID(t *testing.T) {
	client, probe := newJWTSearchClient(t, NewJWTClaimsTenantInterceptor(newJWTTestConfig()))

	token := mintTestJWT(t, authz.Claims{
		Subject: uuid.New().String(),
		// TenantID deliberately absent.
		Roles: []string{string(authz.RoleOrgAdmin)},
	})

	_, err := client.Search(withBearer(context.Background(), "Bearer "+token), &searchv1.SearchRequest{})
	require.Error(t, err)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Equal(t, 0, probe.invocations)
}

// ---------------------------------------------------------------------------
// AC5 — both context keys on success, neither on denial.
// ---------------------------------------------------------------------------

func TestJWTClaimsTenantInterceptorSetsBothContextKeys(t *testing.T) {
	// Success leg: both keys, from the same validated claim.
	client, probe := newJWTSearchClient(t, NewJWTClaimsTenantInterceptor(newJWTTestConfig()))
	tenantID := uuid.New()
	token := mintTestJWT(t, authz.Claims{
		Subject:  uuid.New().String(),
		TenantID: tenantID.String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
	})
	_, err := client.Search(withBearer(context.Background(), "Bearer "+token), &searchv1.SearchRequest{})
	require.NoError(t, err)

	require.True(t, probe.authzSeen, "authz.TenantContextFrom must find a context")
	require.Equal(t, tenantID.String(), probe.authzTC.TenantID, "authz tenant must equal the claim's tenant_id")
	require.True(t, probe.rlsSeen, "db.TenantIDFromContext must find a context")
	require.Equal(t, tenantID, probe.rlsTenantID, "RLS tenant must be the claim's tenant_id parsed as a UUID")
	require.False(t, probe.rlsB1Admin, "a non-B1 role must not carry the RLS B1 flag")

	// Denial leg: the no-token path attaches NEITHER key. The
	// interceptor is driven directly here so the handler can record
	// what it would have seen; the counter is the load-bearing
	// assertion — if the handler had run, the flags would be its
	// report of the keys actually present on the context it received.
	interceptor := NewJWTClaimsTenantInterceptor(newJWTTestConfig())
	invocations := 0
	sawAuthz, sawRLS := false, false
	_, err = interceptor(context.Background(), &searchv1.SearchRequest{},
		&grpc.UnaryServerInfo{FullMethod: searchv1.SemanticRetrieval_Search_FullMethodName},
		func(ctx context.Context, _ any) (any, error) {
			invocations++
			_, sawAuthz = authz.TenantContextFrom(ctx)
			_, sawRLS = db.TenantIDFromContext(ctx)
			return nil, nil
		})
	require.Error(t, err)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Equal(t, 0, invocations, "the denial path must not invoke the handler")
	require.False(t, sawAuthz, "no authz tenant context on the denial path")
	require.False(t, sawRLS, "no db/RLS tenant context on the denial path")

	// Pass-through leg: a method OUTSIDE the enforced set reaches its
	// handler untouched, with neither key attached. This is the leg
	// that keeps the enrollment RPCs, the mesh health probes and the
	// auth minting surface working — the blast radius the ticket's
	// Risk #1 is about. Retrieve is driven through the GENERATED
	// client stub, so the method name on the wire is the descriptor's
	// own, not one this file typed.
	_, err = client.Retrieve(withBearer(context.Background(), "Bearer "+token), &searchv1.RetrieveRequest{})
	require.NoError(t, err, "a non-enforced method must not be refused by this interceptor")
	require.Equal(t, 1, probe.retrieveInvocations)
	require.False(t, probe.retrieveAuthzSeen, "the interceptor must not attach the authz key to an unenforced method")
	require.False(t, probe.retrieveRLSSeen, "the interceptor must not attach the db/RLS key to an unenforced method")
}

// ---------------------------------------------------------------------------
// AC6 — the enforced set is certified against the compiled service
// descriptor, and an emptied set refuses rather than passes through.
// ---------------------------------------------------------------------------

func TestEnforcedSetCoversSearchService(t *testing.T) {
	// Condition 2 + 3. The set the wiring uses is
	// NewSearchEnforcedMethodSet() — the same call server.go makes.
	set := NewSearchEnforcedMethodSet()

	// Build every key of the service FROM THE COMPILED DESCRIPTOR:
	// the service segment and each method segment both come from
	// ServiceDesc, so nothing in this assertion is a literal this
	// file typed. That is what stops a hand-concatenated key in the
	// interceptor from agreeing with an equally hand-concatenated
	// key here.
	descKeys := map[string]struct{}{}
	for _, m := range searchv1.SemanticRetrieval_ServiceDesc.Methods {
		descKeys["/"+searchv1.SemanticRetrieval_ServiceDesc.ServiceName+"/"+m.MethodName] = struct{}{}
	}

	// The generated constant must itself be a real descriptor key —
	// otherwise "the constant agrees with the descriptor" is vacuous.
	_, isDescriptorKey := descKeys[searchv1.SemanticRetrieval_Search_FullMethodName]
	require.True(t, isDescriptorKey,
		"SemanticRetrieval_Search_FullMethodName must be a key of the compiled service descriptor")

	// Condition 2: the wiring's set contains the generated constant.
	_, present := set[searchv1.SemanticRetrieval_Search_FullMethodName]
	require.True(t, present, "the enforced set must contain the generated Search full-method name")

	// Condition 3: R2 scope — exactly one key, and the other three
	// methods of the service are absent.
	require.Len(t, set, 1, "the enforced set must be Search only (R2)")
	for _, excluded := range []string{
		searchv1.SemanticRetrieval_Retrieve_FullMethodName,
		searchv1.SemanticRetrieval_FilterByAvailability_FullMethodName,
		searchv1.SemanticRetrieval_StoreEmbeddings_FullMethodName,
	} {
		_, isDescriptorKey := descKeys[excluded] // pin these too: they are real methods of this service
		require.True(t, isDescriptorKey, "%s must be a real descriptor method", excluded)
		_, present := set[excluded]
		require.False(t, present, "%s must NOT be enforced (they read the tenant from the request body)", excluded)
	}

	// Condition 4: an emptied set refuses rather than passing
	// through. A silently-empty set would be a total fail-open, so
	// the constructor turns it into a codes.Internal refusal. Both
	// spellings of "empty" are covered — a nil map and a non-nil map
	// with no keys are the two wiring mistakes a caller can make.
	for _, tc := range []struct {
		name string
		set  map[string]struct{}
	}{
		{"nil-set", nil},
		{"empty-set", map[string]struct{}{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := newJWTTestConfig()
			cfg.Enforced = tc.set
			refusing := NewJWTClaimsTenantInterceptor(cfg)

			invocations := 0
			handler := func(ctx context.Context, _ any) (any, error) {
				invocations++
				return &searchv1.SearchResponse{}, nil
			}

			_, err := refusing(context.Background(), &searchv1.SearchRequest{},
				&grpc.UnaryServerInfo{FullMethod: searchv1.SemanticRetrieval_Search_FullMethodName}, handler)
			require.Error(t, err, "an emptied enforced set must refuse, not pass through")
			require.Equal(t, codes.Internal, status.Code(err))

			// Even a method that is NOT in the (empty) set is
			// refused: an empty set means "nothing is known to be
			// safe", not "nothing is enforced".
			_, err = refusing(context.Background(), &searchv1.SearchRequest{},
				&grpc.UnaryServerInfo{FullMethod: searchv1.SemanticRetrieval_Retrieve_FullMethodName}, handler)
			require.Error(t, err)
			require.Equal(t, codes.Internal, status.Code(err))
			require.Equal(t, 0, invocations, "the refusal must happen before the handler")
		})
	}
}

func TestEnforcedSetCoversEachService(t *testing.T) {
	set := NewAvailabilityBookingSearchEnforcedMethodSet()
	// 22, not 19: ADR-040 D1 (TKT-331b) removed SubmitEvidence
	// from the enforced set — it is anonymous and takes the
	// x-tenant-id branch instead. TKT-331j then added the two
	// authenticated wave-2 profile RPCs (Get/SaveProviderProfile),
	// and TKT-307c added the two C-side consumer payment RPCs. TKT-156f
	// adds the dev-only SimulateBookingPayment consumer RPC (23 total).
	require.Len(t, set, 23)

	mustContain := []string{
		availv1.AvailabilityService_QuerySlots_FullMethodName,
		bookingv1.BookingJourneyService_CreateBooking_FullMethodName,
		bookingv1.BookingJourneyService_GetBooking_FullMethodName,
		bookingv1.BookingJourneyService_ListBookings_FullMethodName,
		bookingv1.ConsumerPaymentService_CreatePaymentSetupIntent_FullMethodName,
		bookingv1.ConsumerPaymentService_SavePaymentMethod_FullMethodName,
		bookingv1.BookingJourneyService_ConfirmBooking_FullMethodName,
		bookingv1.BookingJourneyService_RejectBooking_FullMethodName,
		bookingv1.BookingJourneyService_CancelBooking_FullMethodName,
		searchv1.SemanticRetrieval_Search_FullMethodName,
		providerv1.ProviderJourneyService_ListAvailability_FullMethodName,
		providerv1.ProviderJourneyService_GetProviderSettings_FullMethodName,
		providerv1.ProviderJourneyService_PutProviderSettings_FullMethodName,
		providerv1.ProviderJourneyService_CreateAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_GetAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_UpdateAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_DeleteAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_CreateAvailabilityOverride_FullMethodName,
		providerv1.ProviderJourneyService_UpdateAvailabilityOverride_FullMethodName,
		providerv1.ProviderJourneyService_DeleteAvailabilityOverride_FullMethodName,
		providerv1.ProviderJourneyService_GetProviderProfile_FullMethodName,
		providerv1.ProviderJourneyService_SaveProviderProfile_FullMethodName,
	}
	for _, m := range mustContain {
		_, ok := set[m]
		require.True(t, ok, "missing enforced method %s", m)
	}

	_, ok := set[bookingv1.BookingJourneyService_ApplyPaymentSignal_FullMethodName]
	require.False(t, ok, "ApplyPaymentSignal must be OUT of enforced set")
}

// TestProviderJourneyEnforcedSet pins the wave-1 provider-journey
// RPCs in the enforced set (TKT-293b R11): without them the
// service's TenantContext read would be dead code. SubmitEvidence
// is the one deliberate exclusion (ADR-040 D1, TKT-331b): it is
// anonymous and takes the slug branch, never the JWT path.
func TestProviderJourneyEnforcedSet(t *testing.T) {
	set := NewAvailabilityBookingSearchEnforcedMethodSet()
	for _, m := range []string{
		providerv1.ProviderJourneyService_ListAvailability_FullMethodName,
		providerv1.ProviderJourneyService_GetProviderSettings_FullMethodName,
		providerv1.ProviderJourneyService_PutProviderSettings_FullMethodName,
		providerv1.ProviderJourneyService_CreateAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_GetAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_UpdateAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_DeleteAvailabilityBlock_FullMethodName,
		providerv1.ProviderJourneyService_CreateAvailabilityOverride_FullMethodName,
		providerv1.ProviderJourneyService_UpdateAvailabilityOverride_FullMethodName,
		providerv1.ProviderJourneyService_DeleteAvailabilityOverride_FullMethodName,
		providerv1.ProviderJourneyService_GetProviderProfile_FullMethodName,
		providerv1.ProviderJourneyService_SaveProviderProfile_FullMethodName,
	} {
		_, ok := set[m]
		require.True(t, ok, "provider journey RPC %s must be enforced", m)
	}
	_, ok := set[providerv1.ProviderJourneyService_SubmitEvidence_FullMethodName]
	require.False(t, ok, "SubmitEvidence must be OUT of the enforced set (ADR-040 D1 anonymous)")
	_, ok = set[providerv1.ProviderJourneyService_AcceptRedemption_FullMethodName]
	require.False(t, ok, "AcceptRedemption must be OUT of the enforced set (TKT-331i: the redemption token is the credential, no JWT)")
	_, ok = set[searchv1.SemanticRetrieval_Search_FullMethodName]
	require.True(t, ok, "the JWT enforced path is unchanged (Search stays enforced)")
}

// TestAcceptRedemptionAnonymousBranch proves the TKT-331i half of
// the anonymous branch: a no-bearer AcceptRedemption carrying the
// gateway-set x-tenant-slug reaches the handler with tenancy
// attached — the redemption token, not a JWT, is the credential
// on this RPC. No other method's JWT rule changes.
func TestAcceptRedemptionAnonymousBranch(t *testing.T) {
	cfg := JWTClaimsInterceptorConfig{
		Enforced: NewSearchEnforcedMethodSet(),
		TenantSlugResolver: func(_ context.Context, slug string) (string, bool) {
			if slug == testKnownSlug {
				return testSlugTenantID, true
			}
			return "", false
		},
	}
	interceptor := NewJWTClaimsTenantInterceptor(cfg)

	seen := false
	var got *authz.TenantContext
	handler := func(ctx context.Context, _ any) (any, error) {
		seen = true
		got, _ = authz.TenantContextFrom(ctx)
		return &providerv1.AcceptRedemptionResponse{Accepted: true}, nil
	}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-tenant-slug", testKnownSlug))
	info := &grpc.UnaryServerInfo{FullMethod: providerv1.ProviderJourneyService_AcceptRedemption_FullMethodName}
	resp, err := interceptor(ctx, &providerv1.AcceptRedemptionRequest{}, info, handler)
	require.NoError(t, err, "a no-bearer AcceptRedemption with a known slug must reach the handler")
	require.True(t, seen, "the handler must have been invoked")
	require.NotNil(t, got, "tenancy must be attached on the anonymous path")
	require.Equal(t, testSlugTenantID, got.TenantID)
	require.Equal(t, "", got.UserID, "the anonymous context carries no caller identity")
	require.Empty(t, got.Roles)
	require.True(t, resp.(*providerv1.AcceptRedemptionResponse).GetAccepted())
}

// TestPublicProviderReadAnonymousBranch proves TKT-155g: the browser-facing
// public provider read passes through the JWT interceptor with NO bearer and
// receives the default-tenant context. It stays OUT of the enforced set —
// adding it there would 401 every anonymous public read. The handler degrades
// to the dev default via db.TenantIDFromContext (provider_grpc.go:44-51), so
// the RLS key must be attached as well as the authz identity key.
func TestAnonymousMethodsIsClosed(t *testing.T) {
	require.Len(t, anonymousMethods, 4, "the anonymous branch must be an explicit closed list of four full-method names")
	for _, method := range []string{
		providerv1.ProviderJourneyService_SubmitEvidence_FullMethodName,
		providerv1.ProviderJourneyService_GetIntakeRequirements_FullMethodName,
		providerv1.ProviderJourneyService_AcceptRedemption_FullMethodName,
		providerv1.ProviderReadService_GetPublicProviderProfile_FullMethodName,
	} {
		require.Contains(t, anonymousMethods, method)
	}
	_, enforced := NewAvailabilityBookingSearchEnforcedMethodSet()[providerv1.ProviderReadService_GetPublicProviderProfile_FullMethodName]
	require.False(t, enforced, "the public provider read must never be in the enforced set")
}

func TestPublicProviderReadAnonymousBranch(t *testing.T) {
	set := NewAvailabilityBookingSearchEnforcedMethodSet()
	_, enforced := set[providerv1.ProviderReadService_GetPublicProviderProfile_FullMethodName]
	require.False(t, enforced, "public provider read must be OUT of the enforced set (anonymous @Public read)")

	cfg := JWTClaimsInterceptorConfig{
		Enforced: set,
		TenantSlugResolver: func(_ context.Context, slug string) (string, bool) {
			if slug == testKnownSlug {
				return testSlugTenantID, true
			}
			return "", false
		},
		DefaultTenantSlug: testKnownSlug,
	}
	interceptor := NewJWTClaimsTenantInterceptor(cfg)

	seen := false
	var gotAuthz *authz.TenantContext
	var gotRLS uuid.UUID
	var rlsOK bool
	handler := func(ctx context.Context, _ any) (any, error) {
		seen = true
		gotAuthz, _ = authz.TenantContextFrom(ctx)
		gotRLS, rlsOK = db.TenantIDFromContext(ctx)
		return &providerv1.GetPublicProviderProfileResponse{}, nil
	}
	// A bogus Host slug must be ignored: DefaultTenantSlug takes precedence.
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-tenant-slug", "bogus-host-slug-xyz"))
	info := &grpc.UnaryServerInfo{FullMethod: providerv1.ProviderReadService_GetPublicProviderProfile_FullMethodName}
	_, err := interceptor(ctx, &providerv1.GetPublicProviderProfileRequest{}, info, handler)
	require.NoError(t, err, "a no-bearer public provider read with a default slug must reach the handler")
	require.True(t, seen, "the handler must have been invoked")
	require.NotNil(t, gotAuthz, "the anonymous authz tenant context must be attached")
	require.Equal(t, testSlugTenantID, gotAuthz.TenantID, "DefaultTenantSlug overrides the Host slug")
	require.True(t, rlsOK, "the RLS key must be attached: the handler degrades via db.TenantIDFromContext")
	require.Equal(t, testSlugTenantID, gotRLS.String())
}

// TestPublicProviderReadUnresolvedDefaultFailsClosed proves the fail-closed
// half of TKT-155g: a set-but-unresolvable DefaultTenantSlug attaches nothing
// even when the Host slug is known. The interceptor passes the call through;
// the real handler then denies generically on the missing tenant_id.
func TestPublicProviderReadUnresolvedDefaultFailsClosed(t *testing.T) {
	cfg := JWTClaimsInterceptorConfig{
		Enforced: NewAvailabilityBookingSearchEnforcedMethodSet(),
		TenantSlugResolver: func(_ context.Context, slug string) (string, bool) {
			if slug == testKnownSlug {
				return testSlugTenantID, true
			}
			return "", false
		},
		DefaultTenantSlug: "no-such-default-slug",
	}
	interceptor := NewJWTClaimsTenantInterceptor(cfg)

	seen := false
	var gotAuthz *authz.TenantContext
	var rlsOK bool
	handler := func(ctx context.Context, _ any) (any, error) {
		seen = true
		gotAuthz, _ = authz.TenantContextFrom(ctx)
		_, rlsOK = db.TenantIDFromContext(ctx)
		return &providerv1.GetPublicProviderProfileResponse{}, nil
	}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-tenant-slug", testKnownSlug))
	info := &grpc.UnaryServerInfo{FullMethod: providerv1.ProviderReadService_GetPublicProviderProfile_FullMethodName}
	_, err := interceptor(ctx, &providerv1.GetPublicProviderProfileRequest{}, info, handler)
	require.NoError(t, err, "the anonymous branch passes the call through; the handler denies")
	require.True(t, seen, "the handler must have been invoked")
	require.Nil(t, gotAuthz, "no authz tenant may be attached for an unresolvable default slug")
	require.False(t, rlsOK, "no RLS tenant may be attached for an unresolvable default slug")
}

// TKT-332 fixtures: the fake slug resolver (submit_evidence_wiring_test.go)
// knows exactly this one slug.
const (
	testKnownSlug    = "acme"
	testSlugTenantID = "22222222-2222-2222-2222-222222222222"
)

// TestAnonymousSlugKnownAttaches proves the TKT-332 anonymous
// branch: a no-bearer SubmitEvidence carrying the gateway-set
// x-tenant-slug for a known slug reaches the handler with the
// constructed anonymous TenantContext{UserID:"", Roles:[]} under
// the resolved tenant id (D2(c)) — no JWT presented or required.
func TestAnonymousSlugKnownAttaches(t *testing.T) {
	client, probe := newSubmitEvidenceClient(t)

	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-tenant-slug", testKnownSlug)
	ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", "req-332-known")
	resp, err := client.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "an anonymous SubmitEvidence call with a known slug must reach the handler")
	require.NotNil(t, resp)
	require.Equal(t, 1, probe.invocations, "the handler must have been invoked exactly once")
	require.True(t, probe.authzSeen, "authz tenant context must be present on the anonymous path")
	require.Equal(t, "", probe.authzTC.UserID, "the anonymous context carries no caller identity")
	require.Empty(t, probe.authzTC.Roles, "the anonymous context carries no roles")
	require.Equal(t, testSlugTenantID, probe.authzTC.TenantID)
	require.Equal(t, "req-332-known", probe.authzTC.RequestID, "the correlation id rides through from x-request-id")
}

// TestAnonymousSlugUnknownFailsClosed proves the fail-closed half
// of TKT-332: an unknown slug attaches NO tenant context, exactly
// like the absent case, so the handler denies generically (the
// real handler's NOT_FOUND "not found" is pinned in
// providerjourney; the probe records only the attach state).
func TestAnonymousSlugUnknownFailsClosed(t *testing.T) {
	client, probe := newSubmitEvidenceClient(t)

	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-tenant-slug", "unknown-slug-xyz")
	_, err := client.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "the anonymous branch must pass the call through (the handler denies, the interceptor does not)")
	require.Equal(t, 1, probe.invocations, "the handler must have been invoked")
	require.False(t, probe.authzSeen, "no tenant context may be attached for an unknown slug")
}

// TestAnonymousDefaultSlugTakesPrecedenceOverHostSlug proves the
// TKT-332 amendment (user ruling): when DefaultTenantSlug is set
// (dev provided tenant context), it is resolved and attached and
// the bogus Host slug is ignored entirely — even though the Host
// slug is unknown and would fail closed on its own.
func TestAnonymousDefaultSlugTakesPrecedenceOverHostSlug(t *testing.T) {
	client, probe := newSubmitEvidenceClientWithDefault(t, testKnownSlug)

	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-tenant-slug", "bogus-host-slug-xyz")
	resp, err := client.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "an anonymous SubmitEvidence call with a default slug set must reach the handler")
	require.NotNil(t, resp)
	require.Equal(t, 1, probe.invocations, "the handler must have been invoked exactly once")
	require.True(t, probe.authzSeen, "the default tenant context must be attached despite the bogus Host slug")
	require.Equal(t, testSlugTenantID, probe.authzTC.TenantID, "the attached tenant is the default slug's tenant, not the Host slug's")
	require.Equal(t, "", probe.authzTC.UserID)
	require.Empty(t, probe.authzTC.Roles)
}

// TestAnonymousGetIntakeDefaultSlugTakesPrecedence proves AC4:
// the GET joins the same TKT-332 anonymous branch — when
// DefaultTenantSlug is set it is resolved and attached and the
// bogus Host slug is ignored entirely.
func TestAnonymousGetIntakeDefaultSlugTakesPrecedence(t *testing.T) {
	client, probe := newSubmitEvidenceClientWithDefault(t, testKnownSlug)

	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-tenant-slug", "bogus-host-slug-xyz")
	resp, err := client.GetIntakeRequirements(ctx, &providerv1.GetIntakeRequirementsRequest{})
	require.NoError(t, err, "an anonymous GetIntakeRequirements call with a default slug set must reach the handler")
	require.NotNil(t, resp)
	require.Equal(t, 1, probe.invocations, "the handler must have been invoked exactly once")
	require.True(t, probe.authzSeen, "the default tenant context must be attached despite the bogus Host slug")
	require.Equal(t, testSlugTenantID, probe.authzTC.TenantID, "the attached tenant is the default slug's tenant, not the Host slug's")
	require.Equal(t, "", probe.authzTC.UserID)
	require.Empty(t, probe.authzTC.Roles)
}

// TestAnonymousDefaultSlugUnresolvedFailsClosed proves the
// fail-closed half of the amendment: a set-but-unresolvable
// default slug attaches nothing, exactly like an unknown Host
// slug (the handler denies generically; boot is never blocked).
func TestAnonymousDefaultSlugUnresolvedFailsClosed(t *testing.T) {
	client, probe := newSubmitEvidenceClientWithDefault(t, "no-such-default-slug")

	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-tenant-slug", testKnownSlug)
	_, err := client.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "the anonymous branch must pass the call through (the handler denies, the interceptor does not)")
	require.Equal(t, 1, probe.invocations, "the handler must have been invoked")
	require.False(t, probe.authzSeen, "no tenant context may be attached when the default slug does not resolve, even with a known Host slug")
}
