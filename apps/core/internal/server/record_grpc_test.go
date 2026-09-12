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

	"github.com/csprng/core/internal/authz"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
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

// observeLogs swaps the package logger for an observer during the
// test (audit-shape assertions). Restored on cleanup.
func observeLogs(t *testing.T) *observer.ObservedLogs {
	t.Helper()
	core, logged := observer.New(zapcore.DebugLevel)
	old := log
	log = zap.New(core)
	t.Cleanup(func() { log = old })
	return logged
}

// fieldValues flattens every field value of every logged entry to
// strings for containment assertions (record bytes / raw sub must
// never appear).
func fieldValues(logged *observer.ObservedLogs) []string {
	var out []string
	for _, e := range logged.All() {
		for _, f := range e.Context {
			out = append(out, fieldString(f))
		}
	}
	return out
}

func fieldString(f zapcore.Field) string {
	// Only string fields can carry sub/record material; numeric
	// fields (latency_ms) are irrelevant to the containment pins.
	if f.Type == zapcore.StringType {
		return f.String
	}
	return ""
}

// ---------------------------------------------------------------------
// GetRecord: found / dummy / malformed
// ---------------------------------------------------------------------

func TestGetRecordFound(t *testing.T) {
	fx := testRecordFixture(t)
	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.NoError(t, err)
	require.True(t, resp.GetFound())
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

	// Explicit hatch: allowed (dev-only interim).
	fx2 := testRecordFixture(t)
	fx2.srv.Svc.PeerIdentity = func(context.Context) string { return "" }
	fx2.srv.Svc.AllowPlaintext = true
	resp, err := fx2.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx2.user.String()})
	require.NoError(t, err)
	require.True(t, resp.GetFound())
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
// Audit log shape (fingerprint + tenant + outcome + latency; never bytes)
// ---------------------------------------------------------------------

func TestGetRecordAuditFields(t *testing.T) {
	fx := testRecordFixture(t)
	logged := observeLogs(t)
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.user.String()})
	require.NoError(t, err)
	require.Equal(t, 1, logged.Len())

	entry := logged.All()[0]
	fields := map[string]zapcore.Field{}
	for _, f := range entry.Context {
		fields[f.Key] = f
	}
	require.Equal(t, authz.TokenFingerprint(fx.user.String()), fields["sub_fingerprint"].String, "audit carries the sub fingerprint, never the raw sub")
	require.Equal(t, fx.tenant.String(), fields["tenant"].String, "audit carries the derived tenant")
	require.Equal(t, "found", fields["outcome"].String)
	require.Contains(t, fields, "latency_ms", "audit carries the serve latency")
	require.Equal(t, zapcore.Int64Type, fields["latency_ms"].Type)

	for _, v := range fieldValues(logged) {
		require.NotContains(t, v, fx.user.String(), "raw sub must never appear in audit fields")
		require.NotContains(t, v, string(fx.record), "record bytes must never appear in audit fields")
	}
}

func TestGetRecordAuditDummyFields(t *testing.T) {
	fx := testRecordFixture(t)
	logged := observeLogs(t)
	unknown := uuid.New().String()
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: unknown})
	require.NoError(t, err)
	fields := map[string]string{}
	for _, f := range logged.All()[0].Context {
		if f.Type == zapcore.StringType {
			fields[f.Key] = f.String
		}
	}
	require.Equal(t, authz.TokenFingerprint(unknown), fields["sub_fingerprint"])
	require.Equal(t, "unknown", fields["tenant"])
	require.Equal(t, "not-found", fields["outcome"])
}

// ---------------------------------------------------------------------
// No-enumeration equality at the transport boundary
// ---------------------------------------------------------------------

func TestGetRecordNoEnumerationEquality(t *testing.T) {
	fx := testRecordFixture(t)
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
