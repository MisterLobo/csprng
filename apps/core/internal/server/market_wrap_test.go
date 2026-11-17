package server

// TKT-316r — hermetic pins for the market-wrap wire handlers
// (ExportMarketPubkey / StoreMarketWrap).
//
// Pure infra-free: no database, no Transit, no network. The Transit
// keys-read and the opaque-cell store are injected as fakes at the
// handler's seams; the assertion gate runs for real (in-memory
// directory/identity fixtures, same venue as the Save-wire hermetic
// tests).
//
// TestMarketWrapStoreRoundTripUntainted pins:
//
//	(1) nonce length pinned 12 (GCM96) — refusal before any store seam
//	(2) assertion propagation: without a valid x-tenant-assertion the
//	    handler never reaches the store seam; with one, it does
//	(3) cross-tenant byte-identity: tenant A's pubkey bytes are never
//	    served on tenant B's call (and vice versa)
//	(4) RETURNING persist byte-equal to the POSTed cell (wrap_kid,
//	    nonce, ct, tid) — plus a wire-shape pin on the upsert SQL
//	    (ON CONFLICT … DO UPDATE … RETURNING)
//	(5) re-paste overwrites: same (tid, wrap_kid) twice — the memory row
//	    carries the second write's nonce/ct byte-for-byte, exactly one
//	    row exists ("replaceable on re-paste")
//
// Adjacent pins exercised in the same test: kid grammar refusals,
// kid-tid bound to the ROW's tid (cross-tenant kid refused
// PermissionDenied, no oracle), scope constant enforcement (a
// non-empty non-`tenant_market` scope refuses InvalidArgument), and
// the pubkey handler's absence-class mapping (market_kek_absent).

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"

	"github.com/csprng/core/internal/authz"
	catalogadminv1 "github.com/csprng/core/internal/grpc/pb/csprng/catalog_admin/v1"
)

// marketWrapFakeTransit is the scripted keys-reader: per-path canned
// version→PEM maps, call recording, and a scripted absence error.
type marketWrapFakeTransit struct {
	byPath map[string]map[string]string
	err    error
	calls  []string
}

func (f *marketWrapFakeTransit) fn() func(ctx context.Context, keysPath string) (map[string]string, error) {
	return func(_ context.Context, keysPath string) (map[string]string, error) {
		f.calls = append(f.calls, keysPath)
		if f.err != nil {
			return nil, f.err
		}
		m, ok := f.byPath[keysPath]
		if !ok {
			return nil, errMarketKekAbsent
		}
		return m, nil
	}
}

// marketWrapFakeStore is the in-memory cell store: composite-key map,
// replace-on-rewrite semantics (the PRIMARY KEY backstop), call
// recording, RETURNING echo.
type marketWrapFakeStore struct {
	rows  map[string]marketWrappedAPIKeyCell
	calls int
}

func newMarketWrapFakeStore() *marketWrapFakeStore {
	return &marketWrapFakeStore{rows: map[string]marketWrappedAPIKeyCell{}}
}

func (f *marketWrapFakeStore) fn() func(ctx context.Context, db *bun.DB, cell marketWrappedAPIKeyCell) (marketWrappedAPIKeyCell, error) {
	return func(_ context.Context, _ *bun.DB, cell marketWrappedAPIKeyCell) (marketWrappedAPIKeyCell, error) {
		f.calls++
		key := cell.TID.String() + "|" + cell.WrapKid
		f.rows[key] = cell
		return cell, nil
	}
}

func marketWrapCompositeKey(tid uuid.UUID, kid string) string {
	return tid.String() + "|" + kid
}

// marketWrapTestPubkeyPEM generates a transient RSA test key and
// returns its PKIX public-key PEM. Fixture only — never a product
// crypto selection.
func marketWrapTestPubkeyPEM(t *testing.T, bits int) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	block := &pem.Block{Type: "PUBLIC KEY", Bytes: der}
	return string(pem.EncodeToMemory(block))
}

func marketWrapServer(t *testing.T, fx *catalogAdminFx) *CatalogAdminGRPCServer {
	t.Helper()
	return &CatalogAdminGRPCServer{
		DSN:                "",
		AssertionDirectory: fx.directory,
		AssertionIndexer:   &stubBlindIndexer{},
		AssertionAnchors:   fx.repo,
		AssertionRoles:     fx.repo,
	}
}

func marketWrapAssertionCtx(t *testing.T, tid uuid.UUID, slug string) context.Context {
	t.Helper()
	assertion := mintTenantAssertion(t, tid, slug, "admin@catalog.example", "b2.org_admin")
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-tenant-assertion", assertion))
}

func TestMarketWrapStoreRoundTripUntainted(t *testing.T) {
	const slugA, slugB = "marketwrapa", "marketwrapb"

	t.Run("assertion-required-before-any-store", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		kid := fmt.Sprintf("tenant/%s/kek/market/v1", tid)
		req := &catalogadminv1.StoreMarketWrapRequest{
			TenantSlug: slugA, WrapKid: kid,
			Nonce: make([]byte, 12), Ct: []byte("opaque-ct"), Scope: marketWrapScope,
		}
		_, err := srv.StoreMarketWrap(context.Background(), req)
		code, _ := journeyCode(t, err)
		require.Equal(t, codes.Unauthenticated, code)
		require.Equal(t, 0, store.calls, "no valid assertion ⇒ the store seam is never reached")
	})

	t.Run("nonce-length-pinned-12", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		for _, n := range []int{0, 1, 11, 13, 24} {
			t.Run(fmt.Sprintf("len=%d", n), func(t *testing.T) {
				kid := fmt.Sprintf("tenant/%s/kek/market/v1", tid)
				req := &catalogadminv1.StoreMarketWrapRequest{
					TenantSlug: slugA, WrapKid: kid,
					Nonce: make([]byte, n), Ct: []byte("opaque-ct"), Scope: marketWrapScope,
				}
				_, err := srv.StoreMarketWrap(marketWrapAssertionCtx(t, tid, slugA), req)
				code, _ := journeyCode(t, err)
				require.Equal(t, codes.InvalidArgument, code)
			})
		}
		require.Equal(t, 0, store.calls, "an invalid nonce never reaches the store seam")
	})

	t.Run("cross-tenant-byte-identity", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tidA := fx.seedTenant(slugA)
		tidB := fx.seedTenant(slugB)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))
		fx.grant(t, slugB, authz.Role("b2.org_admin"))

		pemA := marketWrapTestPubkeyPEM(t, 2048)
		pemB := marketWrapTestPubkeyPEM(t, 2048)
		fake := &marketWrapFakeTransit{byPath: map[string]map[string]string{
			"transit/keys/tenant/" + tidA.String() + "/kek/market": {"1": pemA},
			"transit/keys/tenant/" + tidB.String() + "/kek/market": {"1": pemB},
		}}
		srv := marketWrapServer(t, fx)
		srv.marketKeysRead = fake.fn()

		respA, err := srv.ExportMarketPubkey(marketWrapAssertionCtx(t, tidA, slugA), &catalogadminv1.ExportMarketPubkeyRequest{TenantSlug: slugA})
		require.NoError(t, err)
		respB, err := srv.ExportMarketPubkey(marketWrapAssertionCtx(t, tidB, slugB), &catalogadminv1.ExportMarketPubkeyRequest{TenantSlug: slugB})
		require.NoError(t, err)

		require.NotEqual(t, respA.GetPublicKeyDerX25519OrRsa(), respB.GetPublicKeyDerX25519OrRsa(),
			"other tenant's pubkey bytes must never be served on this tenant's call")
		require.Equal(t, fmt.Sprintf("tenant/%s/kek/market/v1", tidA), respA.GetKid())
		require.Equal(t, fmt.Sprintf("tenant/%s/kek/market/v1", tidB), respB.GetKid())
		require.Len(t, fake.calls, 2, "each call reads exactly its own tenant's keys path")
		require.Contains(t, fake.calls[0], tidA.String())
		require.Contains(t, fake.calls[1], tidB.String())
	})

	t.Run("returning-persist-byte-equal", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		kid := fmt.Sprintf("tenant/%s/kek/market/v1", tid)
		nonce := []byte("123456789012") // 12 bytes
		ct := []byte{0xde, 0xad, 0xbe, 0xef, 0x00, 0xff}
		req := &catalogadminv1.StoreMarketWrapRequest{
			TenantSlug: slugA, WrapKid: kid, Nonce: nonce, Ct: ct, Scope: marketWrapScope,
		}
		resp, err := srv.StoreMarketWrap(marketWrapAssertionCtx(t, tid, slugA), req)
		require.NoError(t, err)
		require.True(t, resp.GetStored())
		require.Equal(t, kid, resp.GetWrapKid())

		stored, ok := store.rows[marketWrapCompositeKey(tid, kid)]
		require.True(t, ok, "the composite-key row must exist after the upsert")
		require.Equal(t, tid, stored.TID)
		require.Equal(t, kid, stored.WrapKid)
		require.Equal(t, nonce, stored.Nonce)
		require.Equal(t, ct, stored.CT)
		require.Equal(t, marketWrapScope, stored.Scope)
	})

	t.Run("re-paste-overwrites-by-composite-key", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		kid := fmt.Sprintf("tenant/%s/kek/market/v2", tid)
		nonce1 := []byte("aaaaaaaaaaaa")
		nonce2 := []byte("bbbbbbbbbbbb")
		ct1 := []byte("ct-one")
		ct2 := []byte("ct-two")
		req1 := &catalogadminv1.StoreMarketWrapRequest{TenantSlug: slugA, WrapKid: kid, Nonce: nonce1, Ct: ct1, Scope: marketWrapScope}
		req2 := &catalogadminv1.StoreMarketWrapRequest{TenantSlug: slugA, WrapKid: kid, Nonce: nonce2, Ct: ct2, Scope: marketWrapScope}

		_, err := srv.StoreMarketWrap(marketWrapAssertionCtx(t, tid, slugA), req1)
		require.NoError(t, err)
		_, err = srv.StoreMarketWrap(marketWrapAssertionCtx(t, tid, slugA), req2)
		require.NoError(t, err)

		require.Len(t, store.rows, 1, "re-paste under the same (tid, wrap_kid) is one row, never two")
		stored := store.rows[marketWrapCompositeKey(tid, kid)]
		require.Equal(t, nonce2, stored.Nonce, "the re-paste overwrites byte-for-byte")
		require.Equal(t, ct2, stored.CT)
		require.NotEqual(t, nonce1, stored.Nonce)
		require.NotEqual(t, ct1, stored.CT)
	})

	t.Run("cross-tenant-kid-refused-permission-denied", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tidA := fx.seedTenant(slugA)
		tidB := fx.seedTenant(slugB)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		// Kid names tenant B; assertion is tenant A's — the one no-oracle denial.
		kid := fmt.Sprintf("tenant/%s/kek/market/v1", tidB)
		req := &catalogadminv1.StoreMarketWrapRequest{
			TenantSlug: slugA, WrapKid: kid,
			Nonce: make([]byte, 12), Ct: []byte("opaque-ct"), Scope: marketWrapScope,
		}
		_, err := srv.StoreMarketWrap(marketWrapAssertionCtx(t, tidA, slugA), req)
		code, _ := journeyCode(t, err)
		require.Equal(t, codes.PermissionDenied, code)
		require.Equal(t, 0, store.calls)
	})

	t.Run("kid-grammar-refused-invalid-argument", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		for _, bad := range []string{
			"",
			"tenant/" + tid.String() + "/kek/market",
			"tenant/" + tid.String() + "/kek/market/v0",
			"tenant/" + tid.String() + "/kek/market/v01",
			"tenant/" + tid.String() + "/kek/other/v1",
			"tenant/not-a-uuid/kek/market/v1",
			"tenant/" + tid.String() + "/kek/market/v1/extra",
			"Tenant/" + tid.String() + "/kek/market/v1",
		} {
			t.Run(bad, func(t *testing.T) {
				req := &catalogadminv1.StoreMarketWrapRequest{
					TenantSlug: slugA, WrapKid: bad,
					Nonce: make([]byte, 12), Ct: []byte("opaque-ct"), Scope: marketWrapScope,
				}
				_, err := srv.StoreMarketWrap(marketWrapAssertionCtx(t, tid, slugA), req)
				code, _ := journeyCode(t, err)
				require.Equal(t, codes.InvalidArgument, code)
			})
		}
		require.Equal(t, 0, store.calls)
	})

	t.Run("scope-constant-enforced", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		kid := fmt.Sprintf("tenant/%s/kek/market/v1", tid)
		req := &catalogadminv1.StoreMarketWrapRequest{
			TenantSlug: slugA, WrapKid: kid,
			Nonce: make([]byte, 12), Ct: []byte("opaque-ct"), Scope: "not_tenant_market",
		}
		_, err := srv.StoreMarketWrap(marketWrapAssertionCtx(t, tid, slugA), req)
		code, _ := journeyCode(t, err)
		require.Equal(t, codes.InvalidArgument, code)
		require.Equal(t, 0, store.calls)
	})

	t.Run("ct-bounds", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		store := newMarketWrapFakeStore()
		srv := marketWrapServer(t, fx)
		srv.storeMarketWrap = store.fn()

		kid := fmt.Sprintf("tenant/%s/kek/market/v1", tid)
		for _, ct := range [][]byte{nil, {}, make([]byte, marketWrapMaxCTBytes+1)} {
			req := &catalogadminv1.StoreMarketWrapRequest{
				TenantSlug: slugA, WrapKid: kid,
				Nonce: make([]byte, 12), Ct: ct, Scope: marketWrapScope,
			}
			_, err := srv.StoreMarketWrap(marketWrapAssertionCtx(t, tid, slugA), req)
			code, _ := journeyCode(t, err)
			require.Equal(t, codes.InvalidArgument, code)
		}
		require.Equal(t, 0, store.calls)
	})

	t.Run("pubkey-absent-class-maps-not-found", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		srv := marketWrapServer(t, fx)
		srv.marketKeysRead = (&marketWrapFakeTransit{}).fn() // no path ⇒ errMarketKekAbsent

		_, err := srv.ExportMarketPubkey(marketWrapAssertionCtx(t, tid, slugA), &catalogadminv1.ExportMarketPubkeyRequest{TenantSlug: slugA})
		code, msg := journeyCode(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "market_kek_absent", msg)
	})

	t.Run("pubkey-transit-outage-maps-unavailable", func(t *testing.T) {
		fx := newCatalogAdminFx(t)
		tid := fx.seedTenant(slugA)
		fx.grant(t, slugA, authz.Role("b2.org_admin"))

		srv := marketWrapServer(t, fx)
		srv.marketKeysRead = (&marketWrapFakeTransit{err: errors.New("dial tcp: connection refused")}).fn()

		_, err := srv.ExportMarketPubkey(marketWrapAssertionCtx(t, tid, slugA), &catalogadminv1.ExportMarketPubkeyRequest{TenantSlug: slugA})
		code, _ := journeyCode(t, err)
		require.Equal(t, codes.Unavailable, code)
	})

	t.Run("upsert-sql-shape-pin", func(t *testing.T) {
		require.Contains(t, marketWrapUpsertSQL, "ON CONFLICT (tid, wrap_kid) DO UPDATE")
		require.Contains(t, marketWrapUpsertSQL, "nonce = EXCLUDED.nonce")
		require.Contains(t, marketWrapUpsertSQL, "ct = EXCLUDED.ct")
		require.Contains(t, marketWrapUpsertSQL, "scope = EXCLUDED.scope")
		require.Contains(t, marketWrapUpsertSQL, "created_at = now()")
		require.Contains(t, marketWrapUpsertSQL, "RETURNING")
		require.Contains(t, marketWrapUpsertSQL, "'tenant_market'")
	})
}
