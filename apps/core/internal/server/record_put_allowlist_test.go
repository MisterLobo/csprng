package server

// TKT-141 F2: the shared `PutRecord` writer is gated by a POSITIVE
// ALLOWLIST, at BOTH surfaces a client can reach — and, since the reason
// rule landed, by a POSITIVE TENANCY REASON on top of it.
//
// LAYER ORDER: ruling 4 of 4 (security DRI) requires the reason rule —
// `tenant_id IS NULL` requires a positively-established B1 tenancy, and a
// bare `authz.ErrNoTenancy` is a REFUSAL — and the supervisor's
// adjudication keeps the sub-shape allowlist as defence in depth. So this
// file pins BOTH: the allowlist tests (the tenant-local sub, and the shared
// vocabulary it admits) are unchanged and still hold; the reason-rule tests
// (TestPutRecordRefusesSubWithNoPositiveB1Reason, and the operator-anchored
// positive control in TestPutRecordAllowlistKeepsTheSharedVocabulary) are
// the F2 acceptance bar.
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
	// shared write still happens, still tenant-less — but only for a
	// POSITIVELY ESTABLISHED operator. TKT-141 F2 (the reason rule,
	// ruling 4 of 4): an empty tenant must be EARNED by an active
	// `b1_admins` row (authz.DeriveTenancy → deriveTenancyForUID), never
	// inferred from a subject that merely has no memberships. This case
	// was previously a bare `uuid.New()`; the membership-less UUID is a
	// refusal now and is pinned in
	// TestPutRecordRefusesSubWithNoPositiveB1Reason.
	operator := uuid.New()
	fx.repo.SeedB1Admin(authz.B1Admin{UserID: operator})
	uuidSub := operator.String()
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: uuidSub, Record: []byte("legacy-uuid-envelope")})
	require.NoError(t, err, "a positively-established B1 operator must still take the legacy write")
	rec, gerr := fx.store.GetRecord(ctx, uuidSub)
	require.NoError(t, gerr)
	require.Equal(t, []byte("legacy-uuid-envelope"), rec.Record)
	require.Nil(t, rec.TenantID, "the legacy path keeps its DeriveTenancy binding")
	require.Nil(t, rec.UserID, "clause (e): the tenant-less write must not populate user_id")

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

// TestPutRecordRefusesSubWithNoPositiveB1Reason is the REASON RULE's own
// pin (TKT-141 F2, ruling 4 of 4), and it is the test that the sub-SHAPE
// allowlist could never have been.
//
// The pre-fix arm read the ABSENCE of a tenancy error as "therefore B1,
// write tenant-less". But authz.ErrNoTenancy means "no memberships at all"
// (or "ambiguous multi-scope") — two different facts, neither of them B1 —
// so that arm stored a tenant-less row for any sub without a membership, and
// a tenant-less row is a global authority for whatever sub presents it.
//
// Three subjects, each a fact the old arm silently treated as operator:
//
//   - a canonical UUID with no `b1_admins` row and no memberships: the exact
//     sub this file's positive control used to present;
//   - an EMAIL-SHAPED sub with no anchor row — a pre-split C-side
//     identifier, and the shape ruling 4 of 4 names as the second thing the
//     allowlist admits. Asserted at the gRPC surface only, because the
//     enrollment wrapper ROUTES email subs to Enroll by design (pinned in
//     TestPutRecordAllowlistKeepsTheSharedVocabulary case 2), so the
//     reason rule has nothing left to refuse there;
//   - plain garbage, as the byte-equality control.
//
// A positively-established operator is the control in the sibling test: this
// one is only meaningful because a real `b1_admins` row still writes.
func TestPutRecordRefusesSubWithNoPositiveB1Reason(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	surfaces := bothPutRecordSurfaces(fx)

	// Premise, asserted: the shape gate ADMITS both of these, so the refusal
	// below is the reason rule's work and not the allowlist's. This is the
	// disagreement between the two layers made executable.
	membershipLessUUID := uuid.New().String()
	emailShaped := "f2-membership-less@example.com"
	require.True(t, authz.SharedRegimeSubAllowlisted(membershipLessUUID),
		"a canonical UUID is on the allowlist — the reason rule is the only gate that can refuse it")
	require.True(t, authz.SharedRegimeSubAllowlisted(emailShaped),
		"an email-shaped sub is on the allowlist too — the ruling's second shape, and the reason rule is the only gate that can refuse it")

	for name, srv := range surfaces {
		t.Run(name, func(t *testing.T) {
			garbage := "not-a-justifiable-subject"
			_, errSub := srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: membershipLessUUID, Record: []byte("must-not-be-stored")})
			_, errGarbage := srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: garbage, Record: []byte("garbage-envelope")})
			require.Error(t, errSub, "a membership-less UUID has no positive B1 reason, so the tenant-less write is refused")
			require.Error(t, errGarbage)

			// The pre-existing generic invalid-request shape, byte-equal to
			// garbage's denial: a subject that exists but holds no tenancy
			// must be indistinguishable from one that does not exist, or the
			// refusal becomes a subject-existence oracle.
			require.Equal(t, codes.InvalidArgument, grpcCodeOf(t, errSub))
			require.Equal(t, "invalid request", grpcMsgOf(t, errSub))
			require.Equal(t, errGarbage.Error(), errSub.Error(),
				"the denial must be byte-equal to the denial for a sub that is not a subject at all")

			// No store write: the refusal precedes PutRecord, so no
			// tenant-less row — the global authority — exists for this sub.
			_, gerr := fx.store.GetRecord(ctx, membershipLessUUID)
			require.ErrorIs(t, gerr, authz.ErrRecordNotFound,
				"a refused subject must leave no row in the shared table")
		})
	}

	t.Run("email-shaped at the gRPC surface", func(t *testing.T) {
		_, err := surfaces["grpc"].PutRecord(ctx, &signalv1.PutRecordRequest{Sub: emailShaped, Record: []byte("must-not-be-stored")})
		require.Error(t, err, "an email-shaped sub with no anchor row resolves no tenancy, so it is not an operator")
		require.Equal(t, codes.InvalidArgument, grpcCodeOf(t, err))
		_, gerr := fx.store.GetRecord(ctx, authz.NormalizeEmail(emailShaped))
		require.ErrorIs(t, gerr, authz.ErrRecordNotFound, "no tenant-less row for a pre-split C-side identifier")
	})

	// The refusals created nothing else either: the enrollment wrapper's
	// routing decision did not fall into the enrollment branch for a
	// rejected non-email sub, so no tenant identity and no anchor row.
	require.Equal(t, 0, fx.ident.IdentityCount(mustChannel(t, fx, "acme")))
	require.Equal(t, 0, fx.users.Count())
}

// mustChannel resolves a tenant channel or fails the test.
func mustChannel(t *testing.T, fx *enrollWireFixture, slug string) authz.TenantChannel {
	t.Helper()
	ch, err := authz.ResolveTenantChannel(context.Background(), fx.tenants, slug)
	require.NoError(t, err)
	return ch
}
