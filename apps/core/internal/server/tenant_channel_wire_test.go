package server

import (
	"context"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// TKT-191 (TKT-141 S3a) — the tenant channel on the wire.
//
// The suite is built around ONE claim, the ticket's no-behavior-change
// contract, and everything else is subordinate to it:
//
//	A request that presents NO channel is byte-identical to the request
//	that existed before the field did, for every pre-existing
//	population.
//
// It is proven three ways, because "it still works" is not the same
// claim as "it is unchanged" (F1's lesson):
//
//  1. WIRE — a pre-TKT-191 peer's bytes are still the pre-TKT-191
//     bytes (golden encodings + an additive-field-number pin).
//  2. NO NEW WORK — the channel-less branch returns the context
//     untouched and calls the tenant directory ZERO times, so there is
//     no new query, no new decision and no new failure mode on any
//     existing flow.
//  3. NO NEW OUTCOME — the same expected response (code, message,
//     claims, found flag, record bytes) for every pre-existing
//     population, asserted per population rather than assumed from the
//     happy path.
//
// What the suite does NOT claim is stated in
// TestChanneledRequestIsANewRegimeNotAnEquivalence: a request that DOES
// present a channel is a new regime with new outcomes, and calling that
// "no behavior change" would be the false claim this suite exists to
// avoid.

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

// countingDirectory wraps the hermetic directory and counts resolution
// calls, so "the channel-less path costs nothing" is a measurement, not
// a claim.
type countingDirectory struct {
	inner *authz.InMemoryTenantDirectory
	calls int
}

func (d *countingDirectory) ResolveTenant(ctx context.Context, slug string) (authz.TenantResolution, error) {
	d.calls++
	return d.inner.ResolveTenant(ctx, slug)
}

func (d *countingDirectory) ResolveTenantByID(ctx context.Context, id uuid.UUID) (authz.TenantResolution, error) {
	d.calls++
	return d.inner.ResolveTenantByID(ctx, id)
}

type wireFixture struct {
	auth   *AuthGRPCServer
	record *RecordGRPCServer
	repo   *authz.InMemoryMembershipRepository
	store  *countingRecordStore
	dir    *countingDirectory
	ch     authz.TenantChannel

	// Pre-existing populations, one field each.
	b2Email      string // legacy single-scope, email-shaped sub
	b2User       uuid.UUID
	b2Tenant     uuid.UUID
	operator     uuid.UUID // B1/ops: one shared login, tenant-less
	multiEmail   string    // legacy multi-scope (ambiguous; S2 denies)
	cSideLogin   string    // fresh C-side tenant-local `sub` (43-char base64url)
	cSideUserID  uuid.UUID
	otherChannel authz.TenantChannel
}

func newWireFixture(t *testing.T) *wireFixture {
	t.Helper()
	ctx := context.Background()
	repo := authz.NewInMemoryMembershipRepository()
	ident := authz.NewInMemoryTenantIdentityStore()
	repo.TenantIdent = ident
	store := &countingRecordStore{InMemoryOpaqueRecordStore: authz.NewInMemoryOpaqueRecordStore()}
	inner := authz.NewInMemoryTenantDirectory()
	dir := &countingDirectory{inner: inner}

	// Channel A: a healthy tenant row, the one every channeled request
	// in this file presents.
	tidA := uuid.New()
	inner.SeedTenant("acme", tidA, true)
	chA, err := authz.ResolveTenantChannel(ctx, inner, "acme")
	require.NoError(t, err)
	require.Equal(t, tidA, chA.TenantID)

	// Channel B: a SECOND healthy tenant, for the cross-tenant negative.
	tidB := uuid.New()
	inner.SeedTenant("globex", tidB, true)
	chB, err := authz.ResolveTenantChannel(ctx, inner, "globex")
	require.NoError(t, err)

	// (1) Legacy single-scope B2: an email-shaped sub whose only
	// membership is tenant A — the population S3a must not disturb.
	b2Email := "b2@example.com"
	b2User := uuid.New()
	repo.SeedUser(authz.User{ID: b2User, Email: b2Email})
	require.NoError(t, repo.AssignRole(ctx, b2User, tidA, authz.RoleOrgAdmin))
	require.NoError(t, store.PutRecord(ctx, authz.OpaqueRecord{
		Sub: authz.NormalizeEmail(b2Email), TenantID: &tidA, Record: []byte("b2-legacy-record"),
	}))

	// (2) B1/ops: a positively established operator with a tenant-less
	// verifier — the shared regime's own population.
	operator := uuid.New()
	repo.SeedB1Admin(authz.B1Admin{UserID: operator})
	require.NoError(t, store.PutRecord(ctx, authz.OpaqueRecord{Sub: operator.String(), Record: []byte("operator-verifier")}))

	// (3) Legacy multi-scope: two memberships, no pick (S2 denies
	// channel-less login for this population — unchanged by S3a).
	multiEmail := "multi@example.com"
	multiUser := uuid.New()
	repo.SeedUser(authz.User{ID: multiUser, Email: multiEmail})
	require.NoError(t, repo.AssignRole(ctx, multiUser, uuid.New(), authz.RoleConsumer))
	require.NoError(t, repo.AssignRole(ctx, multiUser, uuid.New(), authz.RoleConsumer))

	// (4) Fresh C-side: a tenant-local identity in tenant A (S2's
	// channel-scoped enrollment), whose verifier lives tenant-side.
	cSideLogin, err := authz.NewTenantLoginID()
	require.NoError(t, err)
	cSideUserID := uuid.New()
	ident.SeedIdentity(chA, cSideLogin, cSideUserID, []byte("cside-tenant-verifier"), authz.RoleConsumer)

	svc, _ := testAuthService()
	svc.Repo = repo
	return &wireFixture{
		auth: &AuthGRPCServer{Svc: svc, Tenants: dir},
		record: &RecordGRPCServer{Svc: &RecordService{
			Store:         store,
			Repo:          repo,
			Tenants:       dir,
			PeerAllowlist: []string{"signal"},
			PeerIdentity:  func(context.Context) string { return "signal" },
		}},
		repo:         repo,
		store:        store,
		dir:          dir,
		ch:           chA,
		b2Email:      b2Email,
		b2User:       b2User,
		b2Tenant:     tidA,
		operator:     operator,
		multiEmail:   multiEmail,
		cSideLogin:   cSideLogin,
		cSideUserID:  cSideUserID,
		otherChannel: chB,
	}
}

// exchangeOutcome is the WHOLE observable result of an ExchangeAssertion
// call minus the token bytes (which are freshly minted per call and
// carry a timestamp), so "byte-identical" is asserted on every
// contract-visible field rather than on "it did not error".
type exchangeOutcome struct {
	code    codes.Code
	message string
	subject string
	tenant  string
	roles   []string
	token   string
}

func (fx *wireFixture) exchangeOn(t *testing.T, srv *AuthGRPCServer, req *authv1.ExchangeAssertionRequest) exchangeOutcome {
	t.Helper()
	resp, err := srv.ExchangeAssertion(context.Background(), req)
	if err != nil {
		st, _ := status.FromError(err)
		return exchangeOutcome{code: st.Code(), message: st.Message()}
	}
	return exchangeOutcome{
		code:    codes.OK,
		token:   string(resp.GetToken()),
		subject: resp.GetSubject(),
		tenant:  resp.GetTenantId(),
		roles:   append([]string(nil), resp.GetRoles()...),
	}
}

func (fx *wireFixture) exchange(t *testing.T, req *authv1.ExchangeAssertionRequest) exchangeOutcome {
	t.Helper()
	return fx.exchangeOn(t, fx.auth, req)
}

// recordOutcome is the whole observable result of a GetRecord call.
type recordOutcome struct {
	code    codes.Code
	message string
	found   bool
	record  []byte
}

func (fx *wireFixture) getRecord(t *testing.T, req *signalv1.GetRecordRequest) recordOutcome {
	t.Helper()
	resp, err := fx.record.GetRecord(context.Background(), req)
	if err != nil {
		st, _ := status.FromError(err)
		return recordOutcome{code: st.Code(), message: st.Message()}
	}
	return recordOutcome{code: codes.OK, found: resp.GetFound(), record: append([]byte(nil), resp.GetRecord()...)}
}

// assertionFor mints a fresh Signal assertion for sub. The empty jti
// keeps the single-use tracker out of the way (an empty jti is not
// tracked at all), so the SAME assertion bytes can be presented in every
// request shape — which is what the equivalence comparison needs.
func assertionFor(t *testing.T, sub string) []byte {
	t.Helper()
	return []byte(mintAuthTestAssertion(t, sub, authTestSignalIssuer, authTestSignalKid, "",
		time.Now().Add(5*time.Minute), authTestSignalSecret))
}

// ---------------------------------------------------------------------------
// 1. Wire: additive field, unchanged bytes for a pre-TKT-191 peer
// ---------------------------------------------------------------------------

// TestWireChannelFieldIsAdditive pins the contract change itself: the
// exact field number and type on both messages, and NO renumbering,
// retyping or removal of what was already there.
func TestWireChannelFieldIsAdditive(t *testing.T) {
	for _, tc := range []struct {
		name    string
		desc    protoreflect.MessageDescriptor
		channel protoreflect.FieldNumber
		want    map[int32]protoreflect.Kind
		note    string
	}{
		{
			name:    "auth.v1.ExchangeAssertionRequest",
			desc:    (&authv1.ExchangeAssertionRequest{}).ProtoReflect().Descriptor(),
			channel: 4,
			want:    map[int32]protoreflect.Kind{1: protoreflect.BytesKind, 2: protoreflect.BytesKind, 3: protoreflect.BytesKind, 4: protoreflect.StringKind},
			note:    "assertion/pake_proof/pake_record untouched; tenant_id added as 4",
		},
		{
			name:    "signal.v1.GetRecordRequest",
			desc:    (&signalv1.GetRecordRequest{}).ProtoReflect().Descriptor(),
			channel: 2,
			want:    map[int32]protoreflect.Kind{1: protoreflect.StringKind, 2: protoreflect.StringKind},
			note:    "sub untouched at 1; tenant_id added as 2",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := tc.desc.Fields()
			require.Equal(t, len(tc.want), fields.Len(), "field count changed: %s", tc.note)
			for i := 0; i < fields.Len(); i++ {
				f := fields.Get(i)
				kind, ok := tc.want[int32(f.Number())]
				require.True(t, ok, "unexpected field number %d (%s) in %s", f.Number(), f.Name(), tc.name)
				require.Equal(t, kind, f.Kind(), "field %d (%s) changed type in %s", f.Number(), f.Name(), tc.name)
			}
			ch := fields.ByNumber(tc.channel)
			require.Equal(t, "tenant_id", string(ch.Name()))
			require.Equal(t, "tenantId", ch.JSONName())
		})
	}
}

// TestWireChannelAbsentIsThePreTKT191Encoding is the wire-compatibility
// pin: a peer built before this field existed sends exactly these bytes,
// and they must still encode to exactly these bytes. The goldens are
// hand-computed from the PRE-TKT-191 descriptors (fields 1/2/3 for the
// exchange request, field 1 for the record read), so a renumbering, a
// re-type or a new field with a non-zero default fails here rather than
// in a cross-version deploy.
func TestWireChannelAbsentIsThePreTKT191Encoding(t *testing.T) {
	exchange, err := proto.Marshal(&authv1.ExchangeAssertionRequest{
		Assertion: []byte("A"), PakeProof: []byte("B"), PakeRecord: []byte("C"),
	})
	require.NoError(t, err)
	require.Equal(t, "0a01411201421a0143", hex.EncodeToString(exchange),
		"the pre-TKT-191 exchange request must encode byte-identically")

	read, err := proto.Marshal(&signalv1.GetRecordRequest{Sub: "abc"})
	require.NoError(t, err)
	require.Equal(t, "0a03616263", hex.EncodeToString(read),
		"the pre-TKT-191 record read must encode byte-identically")

	// proto3 gives a scalar string no presence, so "absent" and "empty"
	// are the same value — and both must mean the channel-less regime.
	require.Empty(t, (&signalv1.GetRecordRequest{}).GetTenantId())
	require.Empty(t, (&authv1.ExchangeAssertionRequest{}).GetTenantId())
}

// ---------------------------------------------------------------------------
// 2 + 3. The no-behavior-change contract, per population
// ---------------------------------------------------------------------------

// TestExchangeAssertionChannelLessIsUnchanged is the equivalence test for
// the exchange surface. For EVERY pre-existing population the outcome is
// the same expected outcome whether the field is absent (a pre-TKT-191
// peer), present-but-empty, or whitespace — asserted field by field, and
// the minted token's claims are re-read so the token itself is covered.
func TestExchangeAssertionChannelLessIsUnchanged(t *testing.T) {
	fx := newWireFixture(t)

	populations := []struct {
		name string
		sub  string
		want exchangeOutcome
	}{
		{
			name: "legacy single-scope B2 (email sub) mints, tenancy repo-derived",
			sub:  fx.b2Email,
			want: exchangeOutcome{
				code: codes.OK, subject: fx.b2User.String(), tenant: fx.b2Tenant.String(),
				roles: []string{string(authz.RoleOrgAdmin)},
			},
		},
		{
			name: "B1/ops mints tenant-less",
			sub:  fx.operator.String(),
			want: exchangeOutcome{
				code: codes.OK, subject: fx.operator.String(), tenant: "",
				roles: []string{string(authz.RoleB1PlatformAdmin)},
			},
		},
		{
			name: "legacy multi-scope denies (S2's no-pick, unchanged)",
			sub:  fx.multiEmail,
			want: exchangeOutcome{code: codes.Unauthenticated, message: "invalid or expired token"},
		},
		{
			name: "fresh C-side tenant-local sub denies channel-less",
			sub:  fx.cSideLogin,
			want: exchangeOutcome{code: codes.Unauthenticated, message: "invalid or expired token"},
		},
		{
			name: "unknown sub denies",
			sub:  "nobody@example.com",
			want: exchangeOutcome{code: codes.Unauthenticated, message: "invalid or expired token"},
		},
		{
			name: "membership-less sub denies",
			sub:  "membershipless@example.com",
			want: exchangeOutcome{code: codes.Unauthenticated, message: "invalid or expired token"},
		},
	}

	for _, pop := range populations {
		t.Run(pop.name, func(t *testing.T) {
			assertion := assertionFor(t, pop.sub)

			absent := fx.exchange(t, &authv1.ExchangeAssertionRequest{Assertion: assertion})
			requireExchangeOutcome(t, absent, pop.want, "field absent")
			empty := fx.exchange(t, &authv1.ExchangeAssertionRequest{Assertion: assertion, TenantId: ""})
			requireExchangeOutcome(t, empty, pop.want, "field empty")
			blank := fx.exchange(t, &authv1.ExchangeAssertionRequest{Assertion: assertion, TenantId: "   "})
			requireExchangeOutcome(t, blank, pop.want, "field whitespace")

			if pop.want.code == codes.OK {
				// The token is the other half of the response: re-read
				// its claims so "the same outcome" covers what the
				// browser will actually store.
				claims, err := authz.ValidateClaims(absent.token, fx.auth.Svc.Validate)
				require.NoError(t, err)
				require.Equal(t, pop.want.subject, claims.Subject)
				require.Equal(t, pop.want.tenant, claims.TenantID)
				require.Equal(t, pop.want.roles, []string(claims.Roles))
			}
		})
	}

	// The measurement behind "no new work": across every population and
	// every channel-less shape, the tenant directory was never asked.
	require.Zero(t, fx.dir.calls,
		"a channel-less request must not consult the tenant directory at all (no new query, no new failure mode)")
}

// TestGetRecordChannelLessIsUnchanged is the same equivalence test for
// the record read, with the record bytes included so "found the same
// record" is asserted and not merely "did not error".
func TestGetRecordChannelLessIsUnchanged(t *testing.T) {
	fx := newWireFixture(t)

	populations := []struct {
		name string
		sub  string
		want recordOutcome
	}{
		{
			name: "legacy single-scope B2 (email sub) is served",
			sub:  fx.b2Email,
			want: recordOutcome{code: codes.OK, found: true, record: []byte("b2-legacy-record")},
		},
		{
			name: "B1/ops is served the tenant-less verifier",
			sub:  fx.operator.String(),
			want: recordOutcome{code: codes.OK, found: true, record: []byte("operator-verifier")},
		},
		{
			name: "legacy multi-scope serves found=false (the dummy path)",
			sub:  fx.multiEmail,
			want: recordOutcome{code: codes.OK, found: false},
		},
		{
			name: "fresh C-side tenant-local sub serves found=false (the dummy path)",
			sub:  fx.cSideLogin,
			want: recordOutcome{code: codes.OK, found: false},
		},
		{
			name: "unknown sub serves found=false",
			sub:  "nobody@example.com",
			want: recordOutcome{code: codes.OK, found: false},
		},
		{
			name: "empty sub is still the pre-existing shape denial",
			sub:  "",
			want: recordOutcome{code: codes.InvalidArgument, message: "invalid request"},
		},
		{
			name: "overlong sub is still the pre-existing shape denial",
			sub:  strings.Repeat("s", authz.MaxSubLen+1),
			want: recordOutcome{code: codes.InvalidArgument, message: "invalid request"},
		},
	}

	for _, pop := range populations {
		t.Run(pop.name, func(t *testing.T) {
			absent := fx.getRecord(t, &signalv1.GetRecordRequest{Sub: pop.sub})
			requireRecordOutcome(t, absent, pop.want, "field absent")
			empty := fx.getRecord(t, &signalv1.GetRecordRequest{Sub: pop.sub, TenantId: ""})
			requireRecordOutcome(t, empty, pop.want, "field empty")
			blank := fx.getRecord(t, &signalv1.GetRecordRequest{Sub: pop.sub, TenantId: "\t\n"})
			requireRecordOutcome(t, blank, pop.want, "field whitespace")
		})
	}

	require.Zero(t, fx.dir.calls,
		"a channel-less read must not consult the tenant directory at all")
}

// TestChannelLessOutcomeIsIndependentOfTheWiring is the control half of
// the equivalence claim: a server with NO tenant directory is the
// pre-TKT-191 server, and it must answer a channel-less request exactly
// like the wired one. Without this control, "same outcome" could be an
// accident of the fixture rather than a property of the request.
func TestChannelLessOutcomeIsIndependentOfTheWiring(t *testing.T) {
	fx := newWireFixture(t)
	unwired := &AuthGRPCServer{Svc: fx.auth.Svc} // the pre-TKT-191 shape
	for _, sub := range []string{fx.b2Email, fx.operator.String(), fx.cSideLogin} {
		assertion := assertionFor(t, sub)
		req := &authv1.ExchangeAssertionRequest{Assertion: assertion}
		before := fx.exchangeOn(t, unwired, req)
		after := fx.exchangeOn(t, fx.auth, req)
		requireExchangeOutcome(t, before, exchangeOutcome{
			code: after.code, message: after.message, subject: after.subject,
			tenant: after.tenant, roles: after.roles,
		}, "unwired vs wired, sub "+sub)
	}
	require.Zero(t, fx.dir.calls, "the unwired control must not resolve anything either")

	// The unwired server cannot serve a channeled request, and says so
	// with the SAME generic denial as a bad assertion — no "unknown
	// tenant", no second outcome. This is the fail-closed half.
	got := fx.exchangeOn(t, unwired, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, fx.b2Email),
		TenantId:  fx.ch.TenantID.String(),
	})
	require.Equal(t, codes.Unauthenticated, got.code)
	require.Equal(t, "invalid or expired token", got.message)
}

func requireExchangeOutcome(t *testing.T, got, want exchangeOutcome, shape string) {
	t.Helper()
	require.Equal(t, want.code, got.code, "%s: code", shape)
	require.Equal(t, want.message, got.message, "%s: message", shape)
	require.Equal(t, want.subject, got.subject, "%s: subject", shape)
	require.Equal(t, want.tenant, got.tenant, "%s: tenant", shape)
	require.Equal(t, want.roles, got.roles, "%s: roles", shape)
}

func requireRecordOutcome(t *testing.T, got, want recordOutcome, shape string) {
	t.Helper()
	require.Equal(t, want.code, got.code, "%s: code", shape)
	require.Equal(t, want.message, got.message, "%s: message", shape)
	require.Equal(t, want.found, got.found, "%s: found", shape)
	require.Equal(t, want.record, got.record, "%s: record bytes", shape)
}

// ---------------------------------------------------------------------------
// Fail closed: a presented channel that cannot be resolved
// ---------------------------------------------------------------------------

// TestPresentedChannelFailsClosedIndistinguishably pins the negative half
// of the trust statement: whatever is wrong with a presented channel, the
// answer is the SAME generic one the surface already gave, so the field
// cannot become a tenant-existence oracle. A presented-but-unusable
// channel also never degrades to the shared regime — a subject that
// WOULD have authenticated channel-less is still denied.
func TestPresentedChannelFailsClosedIndistinguishably(t *testing.T) {
	fx := newWireFixture(t)
	badChannels := []struct {
		name string
		id   string
	}{
		{"malformed", "not-a-uuid"},
		{"unknown tenant", uuid.New().String()},
		{"inactive tenant", fx.seedInactiveTenant()},
		{"row disagrees with the naming rule (F3)", fx.seedDivergentTenant()},
	}

	for _, bc := range badChannels {
		t.Run("exchange/"+bc.name, func(t *testing.T) {
			got := fx.exchange(t, &authv1.ExchangeAssertionRequest{
				Assertion: assertionFor(t, fx.b2Email),
				TenantId:  bc.id,
			})
			require.Equal(t, codes.Unauthenticated, got.code)
			require.Equal(t, "invalid or expired token", got.message,
				"a bad channel must be byte-equal to the surface's generic denial")
		})
		t.Run("getrecord/"+bc.name, func(t *testing.T) {
			before := fx.store.calls.Load()
			got := fx.getRecord(t, &signalv1.GetRecordRequest{Sub: fx.operator.String(), TenantId: bc.id})
			require.Equal(t, codes.InvalidArgument, got.code, "shape denial, never a tenancy disclosure")
			require.Equal(t, "invalid request", got.message)
			require.False(t, got.found, "a channel that does not resolve must never serve a record")
			require.Equal(t, before, fx.store.calls.Load(), "no store touch before the channel resolves")
		})
	}
}

// TestPresentedChannelDenialMatchesTheGarbageSubDenial is the
// indistinguishability pin in its strongest form: a probe that swaps the
// tenant id for garbage learns NOTHING it could not learn by swapping
// the sub for garbage.
func TestPresentedChannelDenialMatchesTheGarbageSubDenial(t *testing.T) {
	fx := newWireFixture(t)
	badChannel := fx.getRecord(t, &signalv1.GetRecordRequest{Sub: fx.operator.String(), TenantId: uuid.New().String()})
	// The pre-existing shape denials on this surface: an empty and an
	// overlong `sub`. Neither is a "tenancy" answer, and neither may be
	// told apart from an unusable channel.
	for _, shape := range []string{"", strings.Repeat("s", authz.MaxSubLen+1)} {
		garbageSub := fx.getRecord(t, &signalv1.GetRecordRequest{Sub: shape})
		require.Equal(t, garbageSub.code, badChannel.code, "sub %d bytes", len(shape))
		require.Equal(t, garbageSub.message, badChannel.message, "sub %d bytes", len(shape))
	}
}

// ---------------------------------------------------------------------------
// The wiring itself: the channel reaches the resolved context
// ---------------------------------------------------------------------------

// TestPresentedChannelReachesDeriveTenancy is the wiring test, and it
// names what it proves: `authz.WithTenantChannel` now has a non-test
// production caller (resolveRequestChannel), and a channeled request is
// served by the CHANNEL regime — the fresh C-side identity mints in the
// tenant the channel names, while the identical request without the
// channel is denied. That difference is the FEATURE (it is only
// reachable because the transport can carry the channel at all), not a
// regression; TestChanneledRequestIsANewRegimeNotAnEquivalence is where
// it is recorded as such.
func TestPresentedChannelReachesDeriveTenancy(t *testing.T) {
	fx := newWireFixture(t)
	assertion := assertionFor(t, fx.cSideLogin)

	channeled := fx.exchange(t, &authv1.ExchangeAssertionRequest{
		Assertion: assertion,
		TenantId:  fx.ch.TenantID.String(),
	})
	require.Equal(t, codes.OK, channeled.code, "the fresh C-side identity must mint in its channel: %+v", channeled)
	require.Equal(t, fx.cSideUserID.String(), channeled.subject,
		"the minted sub is the TENANT-LOCAL user id — the identity a tenant-local login produces")
	require.Equal(t, fx.ch.TenantID.String(), channeled.tenant, "tenancy is the channel's, derived server-side")
	require.Equal(t, []string{string(authz.RoleConsumer)}, channeled.roles)

	// The SAME request without the channel takes the channel-less branch
	// and is denied there (S2's rule, unchanged).
	require.Equal(t, codes.Unauthenticated,
		fx.exchange(t, &authv1.ExchangeAssertionRequest{Assertion: assertion}).code)

	// The record read resolves through the identical helper, exactly once.
	fx.dir.calls = 0
	_, err := fx.record.GetRecord(context.Background(), &signalv1.GetRecordRequest{
		Sub:      fx.cSideLogin,
		TenantId: fx.ch.TenantID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, 1, fx.dir.calls, "a channeled read resolves the channel exactly once")
}

// TestCrossTenantChannelIsNotACrossTenantLogin: a channel naming tenant B
// must not serve an identity that lives in tenant A. The dummy path —
// not a disclosure, not a hit.
func TestCrossTenantChannelIsNotACrossTenantLogin(t *testing.T) {
	fx := newWireFixture(t)
	got := fx.exchange(t, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, fx.cSideLogin),
		TenantId:  fx.otherChannel.TenantID.String(),
	})
	require.Equal(t, codes.Unauthenticated, got.code)
	require.Equal(t, "invalid or expired token", got.message)
}

// TestChanneledRequestIsANewRegimeNotAnEquivalence is the honesty pin
// that keeps this ticket's claim honest. A request that DOES present a
// resolvable channel is a NEW regime: a legacy shared-regime subject
// presented with a channel is NOT served the shared answer, because a
// channeled request reads tenant tables only and that subject's verifier
// is not tenant-side yet (S5's split is what makes it servable). That is
// recorded here as a new outcome and is deliberately NOT counted as
// "no behavior change": the no-behavior-change claim covers CHANNEL-LESS
// requests only, which is every request shape that existed before
// TKT-191, and no pre-TKT-191 caller can set the field.
func TestChanneledRequestIsANewRegimeNotAnEquivalence(t *testing.T) {
	fx := newWireFixture(t)

	// Legacy single-scope B2: served channel-less, not served channeled.
	require.True(t, fx.getRecord(t, &signalv1.GetRecordRequest{Sub: fx.b2Email}).found)
	denied := fx.getRecord(t, &signalv1.GetRecordRequest{Sub: fx.b2Email, TenantId: fx.ch.TenantID.String()})
	require.Equal(t, codes.OK, denied.code)
	require.False(t, denied.found, "a channeled read must not serve the shared regime's row")

	// B1/ops: the operator's request carries no channel by contract
	// (one shared login), and presenting one does not widen it.
	require.True(t, fx.getRecord(t, &signalv1.GetRecordRequest{Sub: fx.operator.String()}).found)
	require.False(t, fx.getRecord(t, &signalv1.GetRecordRequest{Sub: fx.operator.String(), TenantId: fx.ch.TenantID.String()}).found)

	// ...and the fresh C-side identity is the population that only
	// exists BECAUSE of the channel.
	require.False(t, fx.getRecord(t, &signalv1.GetRecordRequest{Sub: fx.cSideLogin}).found)
	require.Equal(t, codes.Unauthenticated, fx.exchange(t, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, fx.cSideLogin),
	}).code)
}

// TestChanneledRequestNeverTakesTheBlindIndexPath is the TKT-191 guard on
// the SECOND read path. `EnrollmentRecordServer.GetRecord` routes an
// email-shaped sub through the blind index (email_lookup → user →
// memberships → the global `public.opaque_records` row) whenever the read
// switch is ON, and that path is the SHARED regime's: it does not know
// about channels at all.
//
// The transport is what makes the question live — before the field, no
// request could express a channel, so the arm was unreachable with one.
// With the field on the wire, a channeled request must land in the
// channel regime and nowhere else, so the wrapper delegates instead: the
// same fixture serves the record channel-less (switch ON, blind index
// path) and does NOT serve it channeled (channel applied, tenant tables
// only, no tenant-side verifier exists yet → the dummy path).
//
// The arm is not retired: a channel-LESS switched read is unchanged, which
// is the point — this is a fail-closed routing guard, and the read-switch
// retirement remains S3c's (TKT-193).
func TestChanneledRequestNeverTakesTheBlindIndexPath(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})
	email := "channeled-blind@example.com"
	record := []byte("opaque-envelope-channeled")
	fx.enrollAndMirror(t, email, record)
	dir := &countingDirectory{inner: fx.tenants}
	fx.srv.inner.Svc.Tenants = dir
	row, err := authz.ResolveTenantChannel(context.Background(), fx.tenants, "acme")
	require.NoError(t, err)

	// Control: the channel-less switched read is served through the
	// blind index, exactly as before TKT-191.
	served, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, served.GetFound(), "a channel-less switched read must still take the blind-index path")
	require.Equal(t, record, served.GetRecord())
	require.Zero(t, dir.calls, "…and it resolves no channel, because it presents none")

	// The same request WITH the channel does not reach that path: it is
	// answered in the channel regime, which has no tenant-side verifier
	// for this legacy shared identity yet (S3b's read), so it is the
	// indistinguishable dummy — never the shared row.
	notServed, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{
		Sub:      email,
		TenantId: row.TenantID.String(),
	})
	require.NoError(t, err)
	require.False(t, notServed.GetFound(),
		"a channeled request must never be served the shared regime's row through the blind index")
	require.Nil(t, notServed.GetRecord())
	require.Equal(t, 1, dir.calls, "the channeled request resolved its channel exactly once")
}

// ---------------------------------------------------------------------------
// Row fixtures that only exist to be un-resolvable
// ---------------------------------------------------------------------------

// seedInactiveTenant adds a row that exists with a NON-active status, so
// the id-keyed resolution denies exactly as an unknown id does.
func (fx *wireFixture) seedInactiveTenant() string {
	id := uuid.New()
	fx.dir.inner.SeedTenant("suspended-co", id, false)
	return id.String()
}

// seedDivergentTenant adds a row whose stored schema_name disagrees with
// the naming rule (TKT-141 F3: a hand-edited row, a legacy row, a
// provisioning bug). It lives in the FIXTURE's directory, so the handler
// resolves it through the same seam every other case goes through.
func (fx *wireFixture) seedDivergentTenant() string {
	id := uuid.New()
	fx.dir.inner.SeedTenantRow("drifted", id, true, "tenant_somewhere_else")
	return id.String()
}
