package server

// TKT-051o: StoreProviderWrappedKeys fail-closed table.
//
// The handler is a refusal shell (no query, no UPDATE anywhere in
// this ticket — AC6). Each subtest injects its fake through
// AuthGRPCServer.ProviderRowLookupOverride and asserts the pinned
// gRPC code + message. Fixture blobs carry valid lengths
// (32/48/12/32) so every case reaches the authz seam; the "no write"
// property is by construction (the handler body contains no update
// call, pinned by AC6's rg bars) and by the test double: the fake
// lookup records calls and returns canned ids, never a row write.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

type fakeProviderRowLookup struct {
	ids []string
	err error
}

func (f *fakeProviderRowLookup) ProviderIDsForUser(_ context.Context, _ string) ([]string, error) {
	return f.ids, f.err
}

func providerStoreReq() *authv1.StoreProviderWrappedKeysRequest {
	return &authv1.StoreProviderWrappedKeysRequest{
		Pubkey:              make([]byte, 32),
		WrappedPrivkey:      make([]byte, 48),
		WrappedPrivkeyNonce: make([]byte, 12),
		KekSalt:             make([]byte, 32),
	}
}

// TestStoreProviderWrappedKeysFailClosed covers all four refusal
// codes: no provider role → PermissionDenied; provider role with no
// row → NotFound "not found"; linkage absent → Unimplemented with
// the named message (also the nil-override production wiring);
// more than one row → the same generic NotFound (never a pick).
func TestStoreProviderWrappedKeysFailClosed(t *testing.T) {
	subject := uuid.NewString()
	tenant := uuid.NewString()
	t.Run("NoProviderRole", func(t *testing.T) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		srv.ProviderRowLookupOverride = &fakeProviderRowLookup{ids: []string{uuid.NewString()}}
		token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleConsumer)})
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.PermissionDenied, code)
		require.Equal(t, "permission denied", msg)
	})
	t.Run("NoRow", func(t *testing.T) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		srv.ProviderRowLookupOverride = &fakeProviderRowLookup{ids: []string{}}
		token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleProvider)})
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "not found", msg)
	})
	t.Run("LinkageAbsent", func(t *testing.T) {
		svc, _ := testAuthService()
		token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleProvider)})
		srv := grpcTestServer(svc)
		srv.ProviderRowLookupOverride = &fakeProviderRowLookup{err: authz.ErrProviderLinkageAbsent}
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.Unimplemented, code)
		require.Equal(t, "provider row ownership linkage not deployed", msg)
		// Production wiring: the nil override reaches the same
		// refusal — never a row, never a write.
		prodSrv := grpcTestServer(svc)
		_, err = prodSrv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg = fetchErr(t, err)
		require.Equal(t, codes.Unimplemented, code)
		require.Equal(t, "provider row ownership linkage not deployed", msg)
	})
	t.Run("MultipleRows", func(t *testing.T) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		srv.ProviderRowLookupOverride = &fakeProviderRowLookup{
			ids: []string{uuid.NewString(), uuid.NewString()},
		}
		token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleProvider)})
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "not found", msg)
	})
}
