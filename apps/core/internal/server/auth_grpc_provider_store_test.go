package server

// TKT-051o: StoreProviderWrappedKeys fail-closed table (extended by
// TKT-051r for AC4).
//
// Each subtest injects its fake through
// AuthGRPCServer.ProviderRowLookupOverride and asserts the pinned
// gRPC code + message. Fixture blobs carry valid lengths
// (32/48/12/32) so every case reaches the authz seam. The "no write"
// property is proven executably (AC4): the subtests for NoRow and
// MultipleRows inject a counted fakeProviderKeysWriter through
// AuthGRPCServer.ProviderKeysWriterOverride — the very seam the
// handler calls on its write path — snapshot its providers row
// (all four blobs) before the call, re-read the row after the call,
// assert equality, and assert updateCallCount == 0. A handler that
// wrote on a refusal path would move both.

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

// fakeProviderKeysWriter is the counted write seam double for AC4:
// it implements authz.ProviderKeysWriter (the interface the handler
// calls on its write path, never an orphan) and records every
// invocation in updateCallCount. Its row mirrors the four blobs a
// real providers row holds; each Update call overwrites the row
// wholesale — exactly the UPDATE semantics — so a handler that
// wrongly wrote on a refusal path would move both the counter and
// the row snapshot, and this test would fail on both.
type fakeProviderKeysWriter struct {
	updateCallCount int
	row             fakeProviderRowSnapshot
}

// fakeProviderRowSnapshot is the four-blob providers row as the
// fake store holds it.
type fakeProviderRowSnapshot struct {
	Pubkey              []byte
	WrappedPrivkey      []byte
	WrappedPrivkeyNonce []byte
	KEKSalt             []byte
}

// UpdateProviderLongTermKeys implements authz.ProviderKeysWriter.
func (f *fakeProviderKeysWriter) UpdateProviderLongTermKeys(_ context.Context, _ uuid.UUID, pubkey, wrappedPrivkey, wrappedPrivkeyNonce, kekSalt []byte) (int64, error) {
	f.updateCallCount++
	f.row = fakeProviderRowSnapshot{
		Pubkey:              append([]byte(nil), pubkey...),
		WrappedPrivkey:      append([]byte(nil), wrappedPrivkey...),
		WrappedPrivkeyNonce: append([]byte(nil), wrappedPrivkeyNonce...),
		KEKSalt:             append([]byte(nil), kekSalt...),
	}
	return 1, nil
}

// snapshot clones the fake store's row for the before/after
// unchanged-row comparison.
func (f *fakeProviderKeysWriter) snapshot() fakeProviderRowSnapshot {
	return fakeProviderRowSnapshot{
		Pubkey:              append([]byte(nil), f.row.Pubkey...),
		WrappedPrivkey:      append([]byte(nil), f.row.WrappedPrivkey...),
		WrappedPrivkeyNonce: append([]byte(nil), f.row.WrappedPrivkeyNonce...),
		KEKSalt:             append([]byte(nil), f.row.KEKSalt...),
	}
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
		writer := &fakeProviderKeysWriter{
			row: fakeProviderRowSnapshot{
				Pubkey:              []byte("sentinel-pubkey"),
				WrappedPrivkey:      []byte("sentinel-wrapped"),
				WrappedPrivkeyNonce: []byte("sentinel-nonce"),
				KEKSalt:             []byte("sentinel-salt"),
			},
		}
		srv.ProviderKeysWriterOverride = writer
		before := writer.snapshot()
		token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleProvider)})
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "not found", msg)
		// No write on resolution failure (AC4): the counted
		// fake on the actual write path never moved, and the
		// providers row is byte-identical before/after.
		require.Equal(t, 0, writer.updateCallCount,
			"updateCallCount must be 0 — the write path must not be reached on NoRow")
		after := writer.snapshot()
		require.Equal(t, before.Pubkey, after.Pubkey, "providers row pubkey must be unchanged after NoRow")
		require.Equal(t, before.WrappedPrivkey, after.WrappedPrivkey, "providers row wrapped_privkey must be unchanged after NoRow")
		require.Equal(t, before.WrappedPrivkeyNonce, after.WrappedPrivkeyNonce, "providers row wrapped_privkey_nonce must be unchanged after NoRow")
		require.Equal(t, before.KEKSalt, after.KEKSalt, "providers row kek_salt must be unchanged after NoRow")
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
		// Production wiring (nil override): with no tenant
		// directory wired, the handler cannot open a tenant
		// handle and the production Bun lookup path refuses
		// with the same linkage-absent outcome — never a row,
		// never a write.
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
		writer := &fakeProviderKeysWriter{
			row: fakeProviderRowSnapshot{
				Pubkey:              []byte("sentinel-pubkey"),
				WrappedPrivkey:      []byte("sentinel-wrapped"),
				WrappedPrivkeyNonce: []byte("sentinel-nonce"),
				KEKSalt:             []byte("sentinel-salt"),
			},
		}
		srv.ProviderKeysWriterOverride = writer
		before := writer.snapshot()
		token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleProvider)})
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "not found", msg)
		// No write on resolution failure (AC4): the counted
		// fake on the actual write path never moved, and the
		// providers row is byte-identical before/after.
		require.Equal(t, 0, writer.updateCallCount,
			"updateCallCount must be 0 — the write path must not be reached on MultipleRows")
		after := writer.snapshot()
		require.Equal(t, before.Pubkey, after.Pubkey, "providers row pubkey must be unchanged after MultipleRows")
		require.Equal(t, before.WrappedPrivkey, after.WrappedPrivkey, "providers row wrapped_privkey must be unchanged after MultipleRows")
		require.Equal(t, before.WrappedPrivkeyNonce, after.WrappedPrivkeyNonce, "providers row wrapped_privkey_nonce must be unchanged after MultipleRows")
		require.Equal(t, before.KEKSalt, after.KEKSalt, "providers row kek_salt must be unchanged after MultipleRows")
	})
}
