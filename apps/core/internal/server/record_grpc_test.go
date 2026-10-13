package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------

// countingRecordStore wraps the in-memory store and counts Get
// calls (the no-cache pin: every handler call must hit the store).
type countingRecordStore struct {
	*authz.InMemoryOpaqueRecordStore
	calls atomic.Int64
}

func (c *countingRecordStore) GetRecord(ctx context.Context, sub string) (authz.OpaqueRecord, error) {
	c.calls.Add(1)
	return c.InMemoryOpaqueRecordStore.GetRecord(ctx, sub)
}

type recordFixture struct {
	srv    *RecordGRPCServer
	store  *countingRecordStore
	repo   *authz.InMemoryMembershipRepository
	user   uuid.UUID
	tenant uuid.UUID
	record []byte
}

// testOperatorRecordFixture is the OPERATOR population: the one shape
// `public.opaque_records` still serves after the TKT-141 S3b demotion
// (TKT-192:184) — a positively-established B1 subject holding its
// `tenant_id IS NULL` verifier row. It is the anti-vacuity POSITIVE
// every demotion negative in this package is paired with: a suite that
// only proved "the C-side population is refused" would pass just as
// happily against a server that served nobody.
//
// `tenant` is uuid.Nil on purpose: an operator has no tenancy at all, so
// the audit label for its serve is `b1` (record_grpc.go), never a tenant
// id — TestGetRecordAuditFields asserts exactly that.
func testOperatorRecordFixture(t *testing.T) *recordFixture {
	t.Helper()
	ctx := context.Background()
	operator := uuid.New()
	repo := authz.NewInMemoryMembershipRepository()
	repo.SeedB1Admin(authz.B1Admin{UserID: operator})
	inner := authz.NewInMemoryOpaqueRecordStore()
	record := []byte("operator-verifier-" + operator.String()[:8])
	require.NoError(t, inner.PutRecord(ctx, authz.OpaqueRecord{Sub: operator.String(), TenantID: nil, Record: record}))
	store := &countingRecordStore{InMemoryOpaqueRecordStore: inner}
	svc := &RecordService{
		Store:          store,
		Repo:           repo,
		GlobalLimiter:  nil,
		SubLimiter:     nil,
		PeerAllowlist:  []string{"signal"},
		AllowPlaintext: false,
		PeerIdentity:   func(context.Context) string { return "signal" },
	}
	return &recordFixture{
		srv: &RecordGRPCServer{Svc: svc}, store: store, repo: repo,
		user: operator, tenant: uuid.Nil, record: record,
	}
}

// testRecordFixture is the DEMOTED C-side population: a subject with a
// real tenancy holding a TENANT-BOUND row in the shared table. Since
// S3b that row is not servable on the channel-less shared path (the
// C-side/B2 arm of both read arms is retired), so a `found=true` against
// this fixture would assert the retired behavior. Tests that need a
// serve use testOperatorRecordFixture; tests that assert refusal,
// denial, shape or cost keep this one, and it is the population the
// demotion pins are written against.
func testRecordFixture(t *testing.T) *recordFixture {
	t.Helper()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := authz.NewInMemoryMembershipRepository()
	require.NoError(t, repo.AssignRole(ctx, user, tenant, authz.RoleOrgAdmin))
	inner := authz.NewInMemoryOpaqueRecordStore()
	record := []byte("record-bytes-" + user.String()[:8])
	require.NoError(t, inner.PutRecord(ctx, authz.OpaqueRecord{Sub: user.String(), TenantID: &tenant, Record: record}))
	store := &countingRecordStore{InMemoryOpaqueRecordStore: inner}
	svc := &RecordService{
		Store:          store,
		Repo:           repo,
		GlobalLimiter:  nil,
		SubLimiter:     nil,
		PeerAllowlist:  []string{"signal"},
		AllowPlaintext: false,
		PeerIdentity:   func(context.Context) string { return "signal" },
	}
	return &recordFixture{
		srv: &RecordGRPCServer{Svc: svc}, store: store, repo: repo,
		user: user, tenant: tenant, record: record,
	}
}

// withRecordAudit attaches the recording fake AuditLogger to a record
// server (mockAuditLogger lives in audit_injection_test.go, same package).
func withRecordAudit(srv *RecordGRPCServer) *mockAuditLogger {
	logger := &mockAuditLogger{}
	srv.Audit = logger
	return logger
}

// ---------------------------------------------------------------------
// GetRecord: found / dummy / malformed
// ---------------------------------------------------------------------

// TestGetRecordFoundServesB1Operator is the surface's POSITIVE control.
//
// Re-pinned at the TKT-141 S3b landing (TKT-192). The pre-demotion
// version served a C-side subject (a tenant member holding a TENANT-BOUND
// shared row) and asserted `found=true` — which is exactly the behavior
// the demotion retired, so the assertion could not survive verbatim. The
// claim it made ("a resolvable record IS served, byte-exact") survives on
// the one population the shared table still serves: `public.opaque_records`
// serves operator/B1 verifiers only, so a positively-established operator
// and its `tenant_id IS NULL` row is the found-path. Renamed, never
// deleted — the found-pin is still a found-pin.
func TestGetRecordFoundServesB1Operator(t *testing.T) {
	fx := testOperatorRecordFixture(t)
	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "the operator's tenant-less verifier is still served from the shared table")
	require.Equal(t, fx.record, resp.GetRecord())
}

func TestGetRecordUnknownSubDummy(t *testing.T) {
	fx := testRecordFixture(t)
	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: uuid.New().String()})
	require.NoError(t, err, "unknown sub is OK + found=false, never NOT_FOUND")
	require.False(t, resp.GetFound())
	require.Empty(t, resp.GetRecord())
}

func TestGetRecordMalformedSub(t *testing.T) {
	fx := testRecordFixture(t)
	for _, sub := range []string{"", strings.Repeat("s", authz.MaxSubLen+1)} {
		_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: sub})
		require.Equal(t, codes.InvalidArgument, grpcCode(err))
		require.Equal(t, "invalid request", grpcStatusMessage(err), "malformed sub uses the shared invalid-request string")
	}
}

func TestGetRecordNilService(t *testing.T) {
	var nilSrv *RecordGRPCServer
	_, err := nilSrv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: "s"})
	require.Equal(t, codes.Unavailable, grpcCode(err))
}

// ---------------------------------------------------------------------
// Peer identity (mTLS Signal-only, fail closed)
// ---------------------------------------------------------------------

func TestGetRecordPeerDenied(t *testing.T) {
	for _, identity := range []string{"mallory", ""} {
		fx := testRecordFixture(t)
		fx.srv.Svc.PeerIdentity = func(context.Context) string { return identity }
		_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
		require.Equal(t, codes.Unauthenticated, grpcCode(err))
		require.Equal(t, "Authentication failed", grpcStatusMessage(err), "peer denial is generic (no oracle)")
	}
}

func TestGetRecordPlaintextHatch(t *testing.T) {
	// Default: plaintext (no identity) fails closed.
	fx := testRecordFixture(t)
	fx.srv.Svc.PeerIdentity = func(context.Context) string { return "" }
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.Equal(t, codes.Unauthenticated, grpcCode(err))

	// Explicit hatch: allowed (dev-only interim). Re-pinned at the S3b
	// landing onto the operator population: "allowed" is only honestly
	// demonstrated by a request that actually SERVES bytes, and the
	// pre-demotion fixture's C-side subject is no longer servable from
	// the shared table at all — so a found=true there would be asserting
	// the retired arm, not the hatch.
	fx2 := testOperatorRecordFixture(t)
	fx2.srv.Svc.PeerIdentity = func(context.Context) string { return "" }
	fx2.srv.Svc.AllowPlaintext = true
	resp, err := fx2.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx2.user.String()})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "the dev-only hatch serves the operator's verifier")
	require.Equal(t, fx2.record, resp.GetRecord(), "…byte-exact, so the hatch is not serving a dummy")
}

// ---------------------------------------------------------------------
// Rate limits (generic denial)
// ---------------------------------------------------------------------

func TestGetRecordRateLimitedGeneric(t *testing.T) {
	fx := testRecordFixture(t)
	fx.srv.Svc.SubLimiter = NewRateLimiter(1, time.Minute)
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.NoError(t, err)
	_, err = fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.Equal(t, codes.ResourceExhausted, grpcCode(err))
	require.Equal(t, "Authentication failed", grpcStatusMessage(err), "rate limit carries the generic body")
}

func TestGetRecordGlobalRateLimitedGeneric(t *testing.T) {
	fx := testRecordFixture(t)
	fx.srv.Svc.GlobalLimiter = NewRateLimiter(1, time.Minute)
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.NoError(t, err)
	_, err = fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: uuid.New().String()})
	require.Equal(t, codes.ResourceExhausted, grpcCode(err))
	require.Equal(t, "Authentication failed", grpcStatusMessage(err))
}

// ---------------------------------------------------------------------
// Fail-closed store/repo
// ---------------------------------------------------------------------

func TestGetRecordStoreOutageUnavailable(t *testing.T) {
	fx := testRecordFixture(t)
	fx.srv.Svc.Store = nil
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.Equal(t, codes.Unavailable, grpcCode(err))
	require.Equal(t, "Authentication failed", grpcStatusMessage(err), "outage never masquerades as unknown-sub")

	fx2 := testRecordFixture(t)
	fx2.srv.Svc.Repo = nil
	_, err = fx2.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx2.user.String()})
	require.Equal(t, codes.Unavailable, grpcCode(err))
}

// ---------------------------------------------------------------------
// No-cache semantics
// ---------------------------------------------------------------------

func TestGetRecordNoCacheHitsStoreEveryCall(t *testing.T) {
	fx := testRecordFixture(t)
	for i := 0; i < 3; i++ {
		_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
		require.NoError(t, err)
	}
	// Unknown subs hit the store too (the dummy path still reads).
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: uuid.New().String()})
	require.NoError(t, err)
	require.Equal(t, int64(4), fx.store.calls.Load(), "every request hits the store — no cache, no memoization")
}

// ---------------------------------------------------------------------
// Signed audit emissions (fake AuditLogger, not zap fields)
// ---------------------------------------------------------------------

// The record success-path authLogInfo lines are deleted (record-lane
// refactor): the signed audit emission is the compliance record and the
// retained authLogWarn lines are the operational channel. These tests pin
// the signed emission via mockAuditLogger.
//
// audit.Option values are opaque outside the audit package, so the fake
// pins what it CAN observe (action, actor, resource, call count per RPC
// path) while the pure payload builders (recordAuditActor,
// unknownTenantMeta) are pinned by unit tests below — the Lane E
// precedent (enrollment_wiring_test.go). outcome/failure_reason/metadata
// travel inline at the call sites and cannot be introspected here.

// TestGetRecordAuditFields pins the signed emission on BOTH halves of the
// post-S3b contract, because the demotion changed which of them reports a
// serve (TKT-192). Before S3b a C-side subject on a tenant-bound row was
// the `outcome=found` example and carried the derived tenant id; that
// population is now the refusal, so the two halves are asserted
// separately rather than one of them being quietly dropped.
func TestGetRecordAuditFields(t *testing.T) {
	// Serve half, on the population the shared table still serves: an
	// operator. Its tenancy is tenant-LESS by definition, so the audit
	// metadata carries the `b1` label (record_grpc.go) — the fake cannot
	// read metadata, so this half pins the observable emission shape
	// (one record.accessed call, service actor, fingerprint resource)
	// and the builder unit tests below pin the tenant_id key.
	t.Run("operator serve", func(t *testing.T) {
		fx := testOperatorRecordFixture(t)
		logger := withRecordAudit(fx.srv)
		resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
		require.NoError(t, err)
		require.True(t, resp.GetFound(), "the operator is the audit serve half (the positive control)")

		calls := logger.callsSnapshot()
		require.Len(t, calls, 1, "a serve emits exactly one signed row")
		require.Equal(t, "record.accessed", calls[0].Action)
		require.Equal(t, audit.ActorTypeService, calls[0].Actor.Type)
		require.Equal(t, "signal", calls[0].Actor.ID, "the mTLS caller identity is the service actor")
		require.Equal(t, "record", calls[0].Resource.Type)
		require.Equal(t, authz.TokenFingerprint(fx.user.String()), calls[0].Resource.ID, "audit carries the sub fingerprint, never the raw sub")
		require.NotEqual(t, fx.user.String(), calls[0].Resource.ID, "raw sub must never appear in the audit emission")
		require.NotEqual(t, string(fx.record), calls[0].Resource.ID, "record bytes must never appear in the audit emission")
	})

	// Demotion half: a C-side subject whose tenant-bound row exists in
	// the shared table. The signed emission must still record the
	// refusal fingerprinted, not anonymous.
	t.Run("demoted C-side read", func(t *testing.T) {
		fx := testRecordFixture(t)
		logger := withRecordAudit(fx.srv)
		resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
		require.NoError(t, err)
		require.False(t, resp.GetFound(), "a tenant-bound C-side row is no longer served (S3b demotion)")

		calls := logger.callsSnapshot()
		require.Len(t, calls, 1, "a refusal emits exactly one signed row")
		require.Equal(t, "record.accessed", calls[0].Action)
		require.Equal(t, audit.ActorTypeService, calls[0].Actor.Type)
		require.Equal(t, "signal", calls[0].Actor.ID)
		require.Equal(t, "record", calls[0].Resource.Type)
		require.Equal(t, authz.TokenFingerprint(fx.user.String()), calls[0].Resource.ID, "the refusal is still fingerprinted, not anonymous")
		require.NotContains(t, calls[0].Resource.ID, fx.tenant.String(), "a demoted read must not surface the tenant it resolved")
	})
}

func TestGetRecordAuditDummyFields(t *testing.T) {
	fx := testRecordFixture(t)
	logger := withRecordAudit(fx.srv)
	unknown := uuid.New().String()
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: unknown})
	require.NoError(t, err)

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1, "an unknown-sub dummy emits exactly one signed row")
	require.Equal(t, "record.accessed", calls[0].Action)
	require.Equal(t, audit.ActorTypeService, calls[0].Actor.Type)
	require.Equal(t, "signal", calls[0].Actor.ID)
	require.Equal(t, "record", calls[0].Resource.Type)
	require.Equal(t, authz.TokenFingerprint(unknown), calls[0].Resource.ID)
	require.NotEqual(t, unknown, calls[0].Resource.ID, "raw sub must never appear in the audit emission")
}

// TestRecordAuditActorMapping pins the pure actor builder: an empty
// caller (plaintext hatch) becomes "unknown", never "".
func TestRecordAuditActorMapping(t *testing.T) {
	a := recordAuditActor("signal")
	require.Equal(t, audit.ActorTypeService, a.Type)
	require.Equal(t, "signal", a.ID)

	a = recordAuditActor("")
	require.Equal(t, audit.ActorTypeService, a.Type)
	require.Equal(t, "unknown", a.ID, "empty caller must never produce an empty actor ID")
}

// TestUnknownTenantMeta pins the minimal metadata for branches where
// tenancy was never resolved: the tenant_id key is present and "unknown".
func TestUnknownTenantMeta(t *testing.T) {
	md := unknownTenantMeta()
	require.Equal(t, "unknown", md["tenant_id"], "unresolved branches carry tenant_id unknown")
}

// ---------------------------------------------------------------------
// No-enumeration equality at the transport boundary
// ---------------------------------------------------------------------

// TestGetRecordNoEnumerationEquality compares a SERVE against a MISS, so
// the population it serves has to be the one the shared table still
// serves. Re-pinned at the S3b landing onto the operator: pinning it to
// the demoted C-side subject would have compared the dummy path against
// the dummy path and measured nothing at all — the vacuous "it always
// refuses" shape the ticket calls worthless.
func TestGetRecordNoEnumerationEquality(t *testing.T) {
	fx := testOperatorRecordFixture(t)
	ctx := context.Background()
	unknown := uuid.New().String()
	const runs = 30
	var knownTotal, unknownTotal time.Duration
	for i := 0; i < runs; i++ {
		start := time.Now()
		known, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: fx.user.String()})
		knownTotal += time.Since(start)
		require.NoError(t, err)
		require.True(t, known.GetFound())
		require.Equal(t, fx.record, known.GetRecord(), "the known side must be a real serve, not a second dummy")

		start = time.Now()
		dummy, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: unknown})
		unknownTotal += time.Since(start)
		require.NoError(t, err, "unknown sub is the same OK code — no oracle")
		require.False(t, dummy.GetFound())
	}
	knownMean := knownTotal / runs
	unknownMean := unknownTotal / runs
	delta := knownMean - unknownMean
	if delta < 0 {
		delta = -delta
	}
	t.Logf("getrecord transport timing: known mean=%v unknown mean=%v delta=%v over %d runs",
		knownMean, unknownMean, delta, runs)
	require.Less(t, delta, 50*time.Millisecond, "known/unknown timing must match within the A-narrow bound")
}

// ---------------------------------------------------------------------
// RateLimiter unit tests
// ---------------------------------------------------------------------

func TestRateLimiterWindow(t *testing.T) {
	l := NewRateLimiter(2, time.Minute)
	now := time.Now()
	l.now = func() time.Time { return now }
	require.True(t, l.Allow("k"))
	require.True(t, l.Allow("k"))
	require.False(t, l.Allow("k"), "third pass in-window denies")
	require.True(t, l.Allow("other"), "limits are per-key")
	now = now.Add(2 * time.Minute)
	require.True(t, l.Allow("k"), "new window re-opens")
}

func TestRateLimiterFailClosedShapes(t *testing.T) {
	var nilLimiter *RateLimiter
	require.True(t, nilLimiter.Allow("k"), "nil limiter disables (allows)")

	deny := NewRateLimiter(0, time.Minute)
	require.False(t, deny.Allow("k"), "max<=0 denies all (fail-closed construction)")

	def := NewRateLimiter(1, 0)
	require.Equal(t, DefaultRecordRateWindow, def.window, "non-positive window falls back")
}

// ---------------------------------------------------------------------
// Wiring helpers
// ---------------------------------------------------------------------

func TestAtoiOr(t *testing.T) {
	require.Equal(t, 60, atoiOr("60", 99))
	require.Equal(t, 99, atoiOr("garbage", 99))
	require.Equal(t, 99, atoiOr("", 99))
	require.Equal(t, -5, atoiOr("-5", 99))
}

func TestNewRecordServiceDefaults(t *testing.T) {
	t.Setenv("CSPRNG_RECORD_PEER_IDS", "")
	t.Setenv("CSPRNG_RECORD_ALLOW_PLAINTEXT", "0")
	t.Setenv("CSPRNG_RECORD_RATE_SUB_PER_MIN", "not-a-number")
	svc := newRecordService(nil, nil)
	require.Equal(t, []string{"signal"}, svc.PeerAllowlist, "blank peer list falls back to the signal default")
	require.False(t, svc.AllowPlaintext)
	require.NotNil(t, svc.SubLimiter)
	require.NotNil(t, svc.GlobalLimiter)
}

func TestNewRecordServiceCustomPeers(t *testing.T) {
	t.Setenv("CSPRNG_RECORD_PEER_IDS", "spiffe://mesh/signal, signal")
	t.Setenv("CSPRNG_RECORD_ALLOW_PLAINTEXT", "1")
	t.Setenv("CSPRNG_RECORD_RATE_SUB_PER_MIN", "7")
	svc := newRecordService(nil, nil)
	require.Equal(t, []string{"spiffe://mesh/signal", "signal"}, svc.PeerAllowlist)
	require.True(t, svc.AllowPlaintext)
	require.Equal(t, 7, svc.SubLimiter.max)
}

// ---------------------------------------------------------------------
// Peer identity extractor (default TLS path, hermetic)
// ---------------------------------------------------------------------

func TestPeerIdentityFromTLS(t *testing.T) {
	// No peer in context → no identity (fail-closed downstream).
	require.Equal(t, "", peerIdentityFromTLS(context.Background()))

	// Non-TLS auth info → no identity.
	nonTLS := peer.NewContext(context.Background(), &peer.Peer{Addr: fakeAddr{}, AuthInfo: nil})
	require.Equal(t, "", peerIdentityFromTLS(nonTLS))

	// TLS with no peer certs → no identity.
	emptyTLS := peer.NewContext(context.Background(), &peer.Peer{
		AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{}},
	})
	require.Equal(t, "", peerIdentityFromTLS(emptyTLS))

	// DNS SAN wins.
	dns := peer.NewContext(context.Background(), &peer.Peer{
		AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{{DNSNames: []string{"signal"}, Subject: pkix.Name{CommonName: "cn-fallback"}}},
		}},
	})
	require.Equal(t, "signal", peerIdentityFromTLS(dns))

	// URI SAN second.
	uri, _ := url.Parse("spiffe://mesh/signal")
	uriCtx := peer.NewContext(context.Background(), &peer.Peer{
		AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{{URIs: []*url.URL{uri}}},
		}},
	})
	require.Equal(t, "spiffe://mesh/signal", peerIdentityFromTLS(uriCtx))

	// CN last resort.
	cn := peer.NewContext(context.Background(), &peer.Peer{
		AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{{Subject: pkix.Name{CommonName: "signal"}}},
		}},
	})
	require.Equal(t, "signal", peerIdentityFromTLS(cn))
}

// fakeAddr is a minimal net.Addr for peer contexts that do not
// exercise the address.
type fakeAddr struct{}

func (fakeAddr) Network() string { return "tcp" }
func (fakeAddr) String() string  { return "fake" }
func grpcStatusMessage(err error) string {
	if err == nil {
		return ""
	}
	st, _ := status.FromError(err)
	return st.Message()
}

// TestNoCredentialStringsInRecordSources extends the P0 rule to
// this slice's record surface.
func TestNoCredentialStringsInRecordSources(t *testing.T) {
	needle := "pass" + "word" // forbidden server-side string; see above
	raw, err := os.ReadFile("record_grpc.go")
	require.NoError(t, err)
	require.NotContains(t, strings.ToLower(string(raw)), needle, "record_grpc.go must not contain a forbidden credential string")
}
