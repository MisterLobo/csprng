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

// fakeProviderKeyRowReader is the re-read double for the
// idempotency guard: it returns the seeded stored row (or err)
// regardless of the write fake, so the guard's decision is
// observable via updateCallCount on the writer.
type fakeProviderKeyRowReader struct {
	row fakeProviderRowSnapshot
	err error
}

func (f *fakeProviderKeyRowReader) ProviderKeyRow(_ context.Context, _ uuid.UUID) (authz.ProviderKeyRowSnapshot, error) {
	if f.err != nil {
		return authz.ProviderKeyRowSnapshot{}, f.err
	}
	return authz.ProviderKeyRowSnapshot{
		Pubkey:              append([]byte(nil), f.row.Pubkey...),
		WrappedPrivkey:      append([]byte(nil), f.row.WrappedPrivkey...),
		WrappedPrivkeyNonce: append([]byte(nil), f.row.WrappedPrivkeyNonce...),
		KEKSalt:             append([]byte(nil), f.row.KEKSalt...),
	}, nil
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

// TestStoreProviderWrappedKeysWrongLength (TKT-051r lead B): every
// blob at short/long/empty lengths must refuse InvalidArgument
// before any I/O, with no write (updateCallCount == 0).
func TestStoreProviderWrappedKeysWrongLength(t *testing.T) {
	subject := uuid.NewString()
	tenant := uuid.NewString()
	cases := []struct {
		name string
		req  *authv1.StoreProviderWrappedKeysRequest
	}{
		{"PubkeyShort", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 31), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 32)}},
		{"PubkeyLong", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 33), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 32)}},
		{"PubkeyEmpty", &authv1.StoreProviderWrappedKeysRequest{Pubkey: nil, WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 32)}},
		{"WrappedPrivkeyShort", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 47), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 32)}},
		{"WrappedPrivkeyLong", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 49), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 32)}},
		{"WrappedPrivkeyEmpty", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: nil, WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 32)}},
		{"WrappedPrivkeyNonceShort", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 11), KekSalt: make([]byte, 32)}},
		{"WrappedPrivkeyNonceLong", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 13), KekSalt: make([]byte, 32)}},
		{"WrappedPrivkeyNonceEmpty", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: nil, KekSalt: make([]byte, 32)}},
		{"KekSaltShort", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 31)}},
		{"KekSaltLong", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: make([]byte, 33)}},
		{"KekSaltEmpty", &authv1.StoreProviderWrappedKeysRequest{Pubkey: make([]byte, 32), WrappedPrivkey: make([]byte, 48), WrappedPrivkeyNonce: make([]byte, 12), KekSalt: nil}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := testAuthService()
			srv := grpcTestServer(svc)
			srv.ProviderRowLookupOverride = &fakeProviderRowLookup{ids: []string{uuid.NewString()}}
			writer := &fakeProviderKeysWriter{row: fakeProviderRowSnapshot{
				Pubkey: []byte("[]"), WrappedPrivkey: []byte("[]"),
				WrappedPrivkeyNonce: []byte("[]"), KEKSalt: []byte("[]"),
			}}
			srv.ProviderKeysWriterOverride = writer
			srv.ProviderKeyRowReaderOverride = &fakeProviderKeyRowReader{row: writer.snapshot()}
			before := writer.snapshot()
			token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleProvider)})
			_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), tc.req)
			code, msg := fetchErr(t, err)
			require.Equal(t, codes.InvalidArgument, code, "%s", tc.name)
			require.Equal(t, "invalid request", msg, "%s", tc.name)
			require.Equal(t, 0, writer.updateCallCount, "updateCallCount must be 0 on wrong-length %s — no write", tc.name)
			after := writer.snapshot()
			require.Equal(t, before.Pubkey, after.Pubkey, "row must be unchanged on %s", tc.name)
			require.Equal(t, before.WrappedPrivkey, after.WrappedPrivkey, "row must be unchanged on %s", tc.name)
			require.Equal(t, before.WrappedPrivkeyNonce, after.WrappedPrivkeyNonce, "row must be unchanged on %s", tc.name)
			require.Equal(t, before.KEKSalt, after.KEKSalt, "row must be unchanged on %s", tc.name)
		})
	}
}

// TestStoreProviderWrappedKeysIdempotency (TKT-051r lead B):
// provisioned row + same material → idempotent success, no write;
// provisioned row + different material → generic NotFound miss, no
// write; unprovisioned row → first write proceeds.
func TestStoreProviderWrappedKeysIdempotency(t *testing.T) {
	subject := uuid.NewString()
	tenant := uuid.NewString()

	provisioned := fakeProviderRowSnapshot{
		Pubkey:              make([]byte, 32),
		WrappedPrivkey:      make([]byte, 48),
		WrappedPrivkeyNonce: make([]byte, 12),
		KEKSalt:             make([]byte, 32),
	}
	for i := range provisioned.Pubkey {
		provisioned.Pubkey[i] = 0xA0 + byte(i)
	}
	for i := range provisioned.WrappedPrivkey {
		provisioned.WrappedPrivkey[i] = 0xB0 + byte(i)
	}
	for i := range provisioned.WrappedPrivkeyNonce {
		provisioned.WrappedPrivkeyNonce[i] = 0xC0 + byte(i)
	}
	for i := range provisioned.KEKSalt {
		provisioned.KEKSalt[i] = 0xD0 + byte(i)
	}
	sameReq := &authv1.StoreProviderWrappedKeysRequest{
		Pubkey:              append([]byte(nil), provisioned.Pubkey...),
		WrappedPrivkey:      append([]byte(nil), provisioned.WrappedPrivkey...),
		WrappedPrivkeyNonce: append([]byte(nil), provisioned.WrappedPrivkeyNonce...),
		KekSalt:             append([]byte(nil), provisioned.KEKSalt...),
	}
	differentReq := &authv1.StoreProviderWrappedKeysRequest{
		Pubkey:              append([]byte(nil), provisioned.Pubkey...),
		WrappedPrivkey:      append([]byte(nil), provisioned.WrappedPrivkey...),
		WrappedPrivkeyNonce: append([]byte(nil), provisioned.WrappedPrivkeyNonce...),
		KekSalt:             append([]byte(nil), provisioned.KEKSalt...),
	}
	differentReq.KekSalt[0] ^= 0xFF

	setup := func(t *testing.T, stored fakeProviderRowSnapshot) (*AuthGRPCServer, *fakeProviderKeysWriter, string) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		srv.ProviderRowLookupOverride = &fakeProviderRowLookup{ids: []string{uuid.NewString()}}
		writer := &fakeProviderKeysWriter{row: stored}
		srv.ProviderKeysWriterOverride = writer
		srv.ProviderKeyRowReaderOverride = &fakeProviderKeyRowReader{row: stored}
		token := mintFetchJWT(t, svc, subject, tenant, []string{string(authz.RoleProvider)})
		return srv, writer, token
	}

	t.Run("SameMaterialReplay", func(t *testing.T) {
		srv, writer, token := setup(t, provisioned)
		before := writer.snapshot()
		resp, err := srv.StoreProviderWrappedKeys(fetchCtx(token), sameReq)
		require.NoError(t, err)
		require.NotNil(t, resp)
		require.Equal(t, int64(32), resp.GetPubkeyLen())
		require.Equal(t, int64(48), resp.GetWrappedPrivkeyLen())
		require.Equal(t, int64(12), resp.GetWrappedPrivkeyNonceLen())
		require.Equal(t, int64(32), resp.GetKekSaltLen())
		require.Equal(t, 0, writer.updateCallCount, "same-material replay must not write")
		after := writer.snapshot()
		require.Equal(t, before.Pubkey, after.Pubkey)
		require.Equal(t, before.WrappedPrivkey, after.WrappedPrivkey)
		require.Equal(t, before.WrappedPrivkeyNonce, after.WrappedPrivkeyNonce)
		require.Equal(t, before.KEKSalt, after.KEKSalt)
	})
	t.Run("DifferentMaterialRefused", func(t *testing.T) {
		srv, writer, token := setup(t, provisioned)
		before := writer.snapshot()
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), differentReq)
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code, "differing material must refuse with the generic miss")
		require.Equal(t, "not found", msg)
		require.Equal(t, 0, writer.updateCallCount, "differing material must not overwrite — updateCallCount must be 0")
		after := writer.snapshot()
		require.Equal(t, before.Pubkey, after.Pubkey, "provisioned row must be unchanged on differing material")
		require.Equal(t, before.WrappedPrivkey, after.WrappedPrivkey)
		require.Equal(t, before.WrappedPrivkeyNonce, after.WrappedPrivkeyNonce)
		require.Equal(t, before.KEKSalt, after.KEKSalt)
	})
	t.Run("UnprovisionedFirstWrite", func(t *testing.T) {
		unprovisioned := fakeProviderRowSnapshot{
			Pubkey: []byte("[]"), WrappedPrivkey: []byte("[]"),
			WrappedPrivkeyNonce: []byte("[]"), KEKSalt: []byte("[]"),
		}
		srv, writer, token := setup(t, unprovisioned)
		resp, err := srv.StoreProviderWrappedKeys(fetchCtx(token), sameReq)
		require.NoError(t, err)
		require.NotNil(t, resp)
		require.Equal(t, 1, writer.updateCallCount, "first write onto an unprovisioned row must proceed")
		after := writer.snapshot()
		require.Equal(t, provisioned.Pubkey, after.Pubkey)
		require.Equal(t, provisioned.WrappedPrivkey, after.WrappedPrivkey)
		require.Equal(t, provisioned.WrappedPrivkeyNonce, after.WrappedPrivkeyNonce)
		require.Equal(t, provisioned.KEKSalt, after.KEKSalt)
	})
}

// TestStoreProviderWrappedKeysProviderSideRoles (TKT-345): the handler
// converts the forwarded `roles[]` claim through authz.ParseRole, so a
// provider-SIDE grant must resolve and write exactly like `c.provider`.
// The wizard-enrolled population holds `c.independent` (RoleIndependent)
// — the fetch surface and the enrollment party-row writer already treat
// the two as provider-side — so a literal RoleProvider gate refused every
// wizard provisioning call with PermissionDenied (HTTP 502 upstream_error
// at the gateway). A consumer-only caller still refuses and never writes.
func TestStoreProviderWrappedKeysProviderSideRoles(t *testing.T) {
	subject := uuid.NewString()
	tenant := uuid.NewString()
	unprovisioned := fakeProviderRowSnapshot{
		Pubkey: []byte("[]"), WrappedPrivkey: []byte("[]"),
		WrappedPrivkeyNonce: []byte("[]"), KEKSalt: []byte("[]"),
	}

	setup := func(t *testing.T, roles []string, stored fakeProviderRowSnapshot) (*AuthGRPCServer, *fakeProviderKeysWriter, string) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		srv.ProviderRowLookupOverride = &fakeProviderRowLookup{ids: []string{uuid.NewString()}}
		writer := &fakeProviderKeysWriter{row: stored}
		srv.ProviderKeysWriterOverride = writer
		srv.ProviderKeyRowReaderOverride = &fakeProviderKeyRowReader{row: stored}
		token := mintFetchJWT(t, svc, subject, tenant, roles)
		return srv, writer, token
	}

	t.Run("IndependentRoleWrites", func(t *testing.T) {
		srv, writer, token := setup(t, []string{string(authz.RoleIndependent)}, unprovisioned)
		resp, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		require.NoError(t, err)
		require.NotNil(t, resp)
		require.Equal(t, int64(32), resp.GetPubkeyLen())
		require.Equal(t, int64(48), resp.GetWrappedPrivkeyLen())
		require.Equal(t, int64(12), resp.GetWrappedPrivkeyNonceLen())
		require.Equal(t, int64(32), resp.GetKekSaltLen())
		require.Equal(t, 1, writer.updateCallCount, "an independent-role caller must reach the write path")
	})

	t.Run("ConsumerOnlyRefused", func(t *testing.T) {
		srv, writer, token := setup(t, []string{string(authz.RoleConsumer)}, unprovisioned)
		_, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerStoreReq())
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.PermissionDenied, code)
		require.Equal(t, "permission denied", msg)
		require.Equal(t, 0, writer.updateCallCount, "a consumer-only caller must never write")
	})
}
