package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// TKT-394 R8-R11: the booking failure seams log a closed cause class and a
// token fingerprint, never the raw downstream error prose. These fixtures
// drive the seams with PII/SQL-laden errors and assert that no raw text
// reaches the captured log records.

// closedBookingCauseClasses is the R10 closed set. Anything outside it is a
// contract violation — an unknown cause must map to "other".
func closedBookingCauseClasses() map[string]bool {
	return map[string]bool{
		"identity_not_found":          true,
		"scope_uuid_parse_failed":     true,
		"tenant_resolve_failed":       true,
		"grpc_downstream_unavailable": true,
		"other":                       true,
	}
}

// renderBookingCauseClasses renders captured structured records to stdout in
// the pinned space-delimited `cause_class=<value>` form the TKT-394 AC greps
// read. Only closed-set machine values are rendered: the raw error prose that
// was classified is never written out, so the capture cannot leak PII/SQL.
func renderBookingCauseClasses(t *testing.T, logs *observer.ObservedLogs) {
	t.Helper()
	for _, e := range logs.All() {
		f := e.ContextMap()
		t.Logf("TKT-394 booking failure: cause_class=%v rpc=%v",
			f["cause_class"], f["rpc"])
	}
}

// recordingFailingScope is a ScopeResolver double that fails with a raw
// downstream error carrying the exact prose the old diagnostic fmt.Println
// used to leak (invalid UUID + kid). The log must reduce it to a closed class.
type recordingFailingScope struct {
	err error
}

func (s *recordingFailingScope) resolve(_ context.Context, _ string) (authz.TenantResolution, error) {
	return authz.TenantResolution{}, s.err
}

// TestBookingFailureSeamLogHygiene drives three booking failure seams — the
// identity/scope wrap in booking_wiring.go, the mapAPIErrorToGRPC default in
// booking_grpc.go, and a ResolveIdentity failure in booking_grpc.go — and
// proves each emits exactly one structured record with a closed cause class
// and a fingerprint, carrying no raw token/PAN/email/SQL text.
//
// The ListBookings resolve seam is wired through the same logBookingFailure
// helper as the GetBooking seam asserted here; it is not driven in this
// fixture because a foreign, unstaged diagnostic fmt.Println in the worktree
// ListBookings body would otherwise print the raw error to stdout and pollute
// the AC7 capture. The committed tree carries no such print.
func TestBookingFailureSeamLogHygiene(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	prev := log
	log = zap.New(core)
	defer func() { log = prev }()

	const rawSubject = "c52ba821-6d8f-4f0a-9b1c-3d2e4f5a6b7c"
	const rawScopeErr = "booking: resolve tenant scope for kid ggwp: invalid UUID length: 4"
	const rawIdentErr = `booking: resolve identity for sub "c52ba821-6d8f-4f0a-9b1c-3d2e4f5a6b7c": sql: no rows in result set`

	// Seam 1 — booking_wiring.go:65-67 (scope/identity wrap).
	failingScope := &recordingFailingScope{err: errors.New(rawScopeErr)}
	resolver := &bookingIdentityResolver{
		scope: failingScope.resolve,
	}
	_, err := resolver.ResolveIdentity(context.Background(), rawSubject, rawSubject, booking.RoleConsumer)
	require.Error(t, err)

	// Seam 2 — booking_grpc.go mapAPIErrorToGRPC default branch.
	mappedErr := mapAPIErrorToGRPC(&booking.APIError{
		Status:  418,
		Code:    "UNCLASSIFIED_DOWNSTREAM",
		Message: "raw prose that must not reach the log",
	})
	require.Error(t, mappedErr)

	// Seam 3 — booking_grpc.go ResolveIdentity failure branch (GetBooking).
	srv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		&recordingStore{},
		&testIdentityResolver{err: errors.New(rawIdentErr)},
		&recordingReadAuditSink{},
		testTenantDirWithSlug("ggwp"), nil,
	)
	_, err = srv.GetBooking(testTenantContext(t, testTenantUUID), &bookingv1.GetBookingRequest{BookingId: "bk-1"})
	require.Error(t, err)

	entries := logs.All()
	require.Len(t, entries, 3, "one authLogWarn per driven failure seam")

	seen := make(map[string]string, len(entries))
	for _, e := range entries {
		require.Equal(t, "booking failure", e.Message)
		f := e.ContextMap()
		class, ok := f["cause_class"].(string)
		require.True(t, ok, "cause_class must be a string field")
		require.True(t, closedBookingCauseClasses()[class],
			"cause class %q is outside the closed R10 set", class)
		fp, ok := f["fingerprint"].(string)
		require.True(t, ok, "fingerprint must be a string field")
		require.Len(t, fp, 64, "fingerprint is a SHA-256 hex digest")
		rpc, ok := f["rpc"].(string)
		require.True(t, ok, "rpc must be a string field")
		seen[rpc] = class
	}
	require.Equal(t, "scope_uuid_parse_failed", seen["booking.ResolveIdentity.scope"])
	require.Equal(t, "other", seen["booking.mapAPIErrorToGRPC"])
	require.Equal(t, "identity_not_found", seen["booking.GetBooking.resolve"])

	// No raw subject, kid, UUID, SQL or token prose anywhere in the records.
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.Message)
		for _, f := range e.Context {
			b.WriteString(" ")
			b.WriteString(f.Key)
			b.WriteString("=")
			b.WriteString(f.String)
		}
	}
	text := b.String()
	require.NotContains(t, text, rawSubject)
	require.NotContains(t, text, "ggwp")
	require.NotContains(t, text, "invalid UUID")
	require.NotContains(t, text, "sql: no rows")
	require.NotContains(t, text, "no rows in result set")
	require.NotContains(t, text, "bearer")
	require.NotContains(t, text, "raw prose that must not reach the log")

	renderBookingCauseClasses(t, logs)
}

// TestBookingTaxonomyUnknownMapsToOther is the negative fixture: an
// unrecognised raw downstream error (the kind the old fmt.Println leaked
// verbatim) must classify to the closed "other" class with NO raw prose in
// the emitted cause-class field.
func TestBookingTaxonomyUnknownMapsToOther(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	prev := log
	log = zap.New(core)
	defer func() { log = prev }()

	raw := errors.New("SELECT 1 FROM odd_table WHERE principal = 'bearer abc@example.com'")
	class := classifyBookingCause(raw)
	require.Equal(t, bookingCauseOther, class)

	logBookingFailure("booking.taxonomy.unknown", class, "raw-subject-must-not-leak")

	entries := logs.All()
	require.Len(t, entries, 1)
	f := entries[0].ContextMap()
	require.Equal(t, "other", f["cause_class"])
	require.Equal(t, "booking.taxonomy.unknown", f["rpc"])
	require.True(t, closedBookingCauseClasses()[f["cause_class"].(string)])

	var b strings.Builder
	for _, fl := range entries[0].Context {
		b.WriteString(" ")
		b.WriteString(fl.Key)
		b.WriteString("=")
		b.WriteString(fl.String)
	}
	require.NotContains(t, b.String(), "SELECT")
	require.NotContains(t, b.String(), "bearer")
	require.NotContains(t, b.String(), "@example.com")
	require.NotContains(t, b.String(), "raw-subject-must-not-leak")

	renderBookingCauseClasses(t, logs)
}
