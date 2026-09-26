package server

// TKT-141 F2: the shared `PutRecord` writer is gated by a POSITIVE
// ALLOWLIST, at BOTH surfaces a client can reach.
//
// WHY THIS FILE IS ITS OWN EVIDENCE
//
// The defect was a WRITE-side cross-regime leak: a tenant-local sub
// resolved no shared membership, `ErrNoTenancy` was read as "B1 /
// tenant-less", and the C-side verifier was written to the shared
// `public.opaque_records` — a second authority for a credential the
// tenant table owns (ADR-025:111). It was invisible to the suite
// because no hermetic test presented a sub the SHARED regime cannot
// justify: every fixture used an email (routed to Enroll) or a UUID
// (the legacy path). These tests present the F2 case and assert the
// rejection is indistinguishable from garbage, at the gRPC surface
// Signal dials and at the enrollment wrapper that delegates to it.
//
// The live counterpart — the actual `public.opaque_records` row count
// across a real S2-style enrollment — is in
// record_put_allowlist_integration_test.go, because a fake store cannot
// observe "a row was written to the wrong table".

import (
	"context"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

// f2TenantLocalSub mints a REAL tenant-local login identifier (43
// base64url chars, the S2 ceremony's shape) and asserts the F2 premise
// in the test itself, so a future change to the minter cannot silently
// turn this into a test about some other shape.
func f2TenantLocalSub(t *testing.T) string {
	t.Helper()
	sub, err := authz.NewTenantLoginID()
	require.NoError(t, err)
	require.Len(t, sub, 43, "the F2 case is the 43-char base64url tenant-local sub")
	require.NotContains(t, sub, "@")
	return sub
}

// putRecorder is the surface both gates live on. The two values below are
// different OBJECTS, not two wrappers: the raw gRPC server Signal dials
// directly, and the wired EnrollmentRecordServer that delegates to it.
type putRecorder interface {
	PutRecord(context.Context, *signalv1.PutRecordRequest) (*signalv1.PutRecordResponse, error)
}

// bothPutRecordSurfaces returns the two servers a client can reach: the
// gRPC service Signal dials directly (the load-bearing layer, whose gate
// is NOT exercised if only the wrapper is asserted) and the enrollment
// wrapper that delegates to it.
func bothPutRecordSurfaces(fx *enrollWireFixture) map[string]putRecorder {
	return allowlistPutSurfaces(fx.srv.inner, fx.srv)
}

// allowlistPutSurfaces pairs the two objects under one name set.
func allowlistPutSurfaces(inner *RecordGRPCServer, wrapped *EnrollmentRecordServer) map[string]putRecorder {
	return map[string]putRecorder{
		"grpc":               inner,
		"enrollment wrapper": wrapped,
	}
}

// TestPutRecordDeniesTenantLocalSubExactlyLikeGarbage is the F2 pin at
// both surfaces: the tenant-local sub and plain garbage produce
// BYTE-EQUAL errors, and neither reaches the store.
func TestPutRecordDeniesTenantLocalSubExactlyLikeGarbage(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	tenantLocal := f2TenantLocalSub(t)
	garbage := "not-a-justifiable-subject"

	for name, srv := range bothPutRecordSurfaces(fx) {
		t.Run(name, func(t *testing.T) {
			_, errLocal := srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: tenantLocal, Record: []byte("tenant-envelope")})
			_, errGarbage := srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: garbage, Record: []byte("garbage-envelope")})
			require.Error(t, errLocal, "a tenant-local sub must not be servable by the shared writer")
			require.Error(t, errGarbage)

			// Byte-equal denial: same code, same string, same length. A
			// tenant-local sub must be indistinguishable from junk, or the
			// gate becomes an oracle that discloses "this subject exists in
			// some tenant".
			require.Equal(t, codes.InvalidArgument, grpcCodeOf(t, errLocal))
			require.Equal(t, grpcMsgOf(t, errGarbage), grpcMsgOf(t, errLocal),
				"the denial strings differ between a tenant-local sub and garbage (tenancy oracle)")
			require.Equal(t, errGarbage.Error(), errLocal.Error(),
				"the denial must be byte-equal, not merely equivalent")
			// And the public string stays the pre-existing one.
			require.Equal(t, "invalid request", grpcMsgOf(t, errLocal))

			// Nothing was written: the denial precedes every store touch, so
			// the shared table cannot gain a second authority for the
			// credential tenant.ident already owns.
			for _, sub := range []string{tenantLocal, garbage} {
				_, gerr := fx.store.GetRecord(ctx, sub)
				require.ErrorIs(t, gerr, authz.ErrRecordNotFound,
					"a denied PutRecord must write no record for %q", sub)
			}
		})
	}

	// The wrapper's routing decision is gated too: no tenant identity and
	// no anchor row was created by the rejected calls (a rejected
	// non-email sub must not fall into the enrollment branch either).
	require.Equal(t, 0, fx.ident.IdentityCount(mustChannel(t, fx, "acme")))
	require.Equal(t, 0, fx.users.Count())
}

// TestPutRecordAllowlistKeepsTheSharedVocabulary is the anti-regression
// half: the two shapes the shared regime legitimately serves still work,
// through the same surfaces, and no other shape slips in.
func TestPutRecordAllowlistKeepsTheSharedVocabulary(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()

	// (1) B1/UUID: the legacy delegation is preserved byte-for-byte — the
	// shared write still happens, still tenant-less with no memberships.
	uuidSub := uuid.New().String()
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: uuidSub, Record: []byte("legacy-uuid-envelope")})
	require.NoError(t, err, "a B1/UUID sub must still take the legacy write")
	rec, gerr := fx.store.GetRecord(ctx, uuidSub)
	require.NoError(t, gerr)
	require.Equal(t, []byte("legacy-uuid-envelope"), rec.Record)
	require.Nil(t, rec.TenantID, "the legacy path keeps its DeriveTenancy binding")

	// (2) Email-shaped: still routed to Enroll (anchor row + tenant
	// identity), and still writes NO global record — the S2 isolation
	// property is untouched by the gate.
	email := "allowlist@example.com"
	require.True(t, authz.SharedRegimeSubAllowlisted(email), "an email identity is on the allowlist by definition")
	_, err = fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("enroll-envelope")})
	require.NoError(t, err, "an email-shaped sub must still route to Enroll")
	fx.requireTenantIdentity(t, "acme", fx.tid, email, authz.RoleConsumer)
	_, gerr = fx.store.GetRecord(ctx, email)
	require.ErrorIs(t, gerr, authz.ErrRecordNotFound, "C-side enrollment must not write a global record")

	// (3) The pre-existing bounds rule still holds at both surfaces: the
	// allowlist must not have widened the accepted set.
	for _, sub := range []string{"", strings.Repeat("s", authz.MaxSubLen+1)} {
		for name, srv := range bothPutRecordSurfaces(fx) {
			_, err := srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: sub, Record: []byte("x")})
			require.Error(t, err, "%s: empty/overlong sub must deny", name)
			require.Equal(t, codes.InvalidArgument, grpcCodeOf(t, err), "%s: sub %d bytes", name, len(sub))
		}
	}
}

// mustChannel resolves a tenant channel or fails the test.
func mustChannel(t *testing.T, fx *enrollWireFixture, slug string) authz.TenantChannel {
	t.Helper()
	ch, err := authz.ResolveTenantChannel(context.Background(), fx.tenants, slug)
	require.NoError(t, err)
	return ch
}
