package server

// TKT-416e fold: the live defect was that the LOGIN path never wrote a
// tenant.auth_sessions row. Core's ExchangeAssertionRequest carries no
// `remember` signal (ADR-017b D1 gives the cookie decision to the BFF), so
// the fix writes one durable (sub, sid) row on every validated tenant mint,
// through the same AuthSessionWriter seam the refresh branch uses. This test
// is hermetic: a recorded fake writer, no DSN, no venue and no live service.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// loginSessionRowWriter is the in-memory test half of the AuthSessionWriter
// seam. It records the rows a validated login mint produced and refuses no
// write: every failure path (denial, store error) is asserted by call count.
type loginSessionRowWriter struct {
	mu      sync.Mutex
	rows    map[string]authz.AuthSessionRow
	scopes  map[string]string
	upserts int
}

func newLoginSessionRowWriter() *loginSessionRowWriter {
	return &loginSessionRowWriter{
		rows:   make(map[string]authz.AuthSessionRow),
		scopes: make(map[string]string),
	}
}

func (w *loginSessionRowWriter) Upsert(_ context.Context, scope authz.AuthSessionScope, row authz.AuthSessionRow) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rows[row.Sub+"|"+row.SessionID] = row
	w.scopes[row.Sub+"|"+row.SessionID] = scope.TenantID
	w.upserts++
	return nil
}

var _ authz.AuthSessionWriter = (*loginSessionRowWriter)(nil)

// TestAuthSessionRowWrittenOnLoginMint is the live-defect carrier: a
// successful validated login mint produces exactly one durable row keyed by
// the minted sid, with validated-credential provenance. A denied mint writes
// nothing — the write sits after validation, never before it.
func TestAuthSessionRowWrittenOnLoginMint(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	writer := newLoginSessionRowWriter()
	srv := &AuthGRPCServer{Svc: svc, AuthSessions: writer}

	resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, user.String())),
	})
	require.NoError(t, err, "a validated tenant login must still mint")
	require.NotEmpty(t, resp.GetToken())

	claims, err := authz.ValidateClaims(string(resp.GetToken()), svc.Validate)
	require.NoError(t, err)

	writer.mu.Lock()
	defer writer.mu.Unlock()
	require.Equal(t, 1, writer.upserts, "exactly one row per validated login mint")
	require.Len(t, writer.rows, 1, "one row per (sub, session_id), never per token")

	key := user.String() + "|" + claims.SessionID
	row, ok := writer.rows[key]
	require.True(t, ok, "no durable row for the minted session; rows = %v", writer.rows)
	require.Equal(t, claims.SessionID, row.SessionID)
	require.Equal(t, user.String(), row.Sub)
	// A new login session seeds its own rotation family; the first refresh
	// rotation replaces it from the validated refresh credential via the
	// writer's ON CONFLICT update.
	require.Equal(t, claims.SessionID, row.RefreshFamilyID)
	require.True(t, row.ExpiresAt.Equal(time.Unix(claims.Expiry, 0).UTC()),
		"expiry comes from the validated credential")
	require.Equal(t, tenant.String(), writer.scopes[key],
		"tenant scope is the validated tenant_id, not a caller string")

	// Negative: an unvalidated/denied mint must not write a row.
	_, err = srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, uuid.New().String())),
	})
	require.Error(t, err, "an unenrolled subject must be denied")
	require.Equal(t, 1, writer.upserts, "a denied mint must write no row")
}
