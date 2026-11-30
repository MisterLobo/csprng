package server

// TKT-207t: IssueSessionTicket handler tests — one test function per
// standing-check outcome (match / mismatch / absent tenant), plus the
// roles, kid/HS256, no-default-secret, x-tenant-id metadata, and
// decision-record probes. Each test asserts its own outcome: match
// mints a non-empty ticket + expires_at; every refusal asserts a gRPC
// error and NO ticket.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	joinTicketTestTenant = "3f2a1b4c-1111-4a2b-8c3d-000000000001"
	joinTicketTestOther  = "9e8d7c6b-2222-4b5a-9d0e-000000000002"
	joinTicketTestRoom   = "room-01"
	joinTicketTestPeer   = "peer-01"
	joinTicketTestSub    = "user-01"
	joinTicketTestSecret = "join-ticket-test-secret"
)

// joinTicketTestCtx builds an incoming context carrying the bearer the
// gateway forwards verbatim, plus the gateway-resolved tenant in
// x-tenant-id metadata (empty tenant omits the metadata pair).
func joinTicketTestCtx(raw, tenant string) context.Context {
	pairs := []string{"authorization", "Bearer " + raw}
	if strings.TrimSpace(tenant) != "" {
		pairs = append(pairs, "x-tenant-id", tenant)
	}
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(pairs...))
}

// joinTicketPrincipal mints a valid Core JWT for sub with tenant + roles
// on the fixture authority.
func joinTicketPrincipal(t *testing.T, svc *AuthService, sub, tenant string, roles []string) string {
	t.Helper()
	raw, err := authz.MintCoreJWT(sub, tenant, roles, svc.Mint)
	require.NoError(t, err)
	return raw
}

// joinTicketCraftJWT signs a Core JWT directly (for principals
// MintCoreJWT refuses to mint — empty/unknown roles).
func joinTicketCraftJWT(t *testing.T, sub, tenant string, roles []string) string {
	t.Helper()
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":       sub,
		"tenant_id": tenant,
		"roles":     roles,
		"aud":       authTestCoreAudience,
		"iss":       authTestCoreIssuer,
		"exp":       now.Add(time.Hour).Unix(),
		"iat":       now.Unix(),
	})
	tok.Header["kid"] = authTestCoreKid
	raw, err := tok.SignedString([]byte(authTestCoreSecret))
	require.NoError(t, err)
	return raw
}

func joinTicketCall(t *testing.T, srv *AuthGRPCServer, ctx context.Context, bodyTenant, room, peer string) (*authv1.IssueSessionTicketResponse, error) {
	t.Helper()
	return srv.IssueSessionTicket(ctx, &authv1.IssueSessionTicketRequest{
		TenantId: bodyTenant,
		RoomId:   room,
		PeerId:   peer,
	})
}

func joinTicketRequireDenied(t *testing.T, resp *authv1.IssueSessionTicketResponse, err error) {
	t.Helper()
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok, "expected a gRPC status error, got %T", err)
	require.Equal(t, codes.Unauthenticated, st.Code())
	require.Equal(t, "invalid or expired token", st.Message())
	if resp != nil {
		require.Empty(t, resp.GetTicket(), "a refusal must carry no ticket")
	}
}

// TestIssueSessionTicket_Match proves the match outcome: principal
// tenant == metadata request tenant mints a non-empty ticket with
// expires_at. The server under test carries a nil Audit logger, so a
// green run also proves nil Audit is a no-op, never a mint blocker.
func TestIssueSessionTicket_Match(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	require.Nil(t, srv.Audit, "fixture server must carry a nil Audit logger")

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	before := time.Now().Unix()
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetTicket())
	require.GreaterOrEqual(t, resp.GetExpiresAt(), before+600)
	require.LessOrEqual(t, resp.GetExpiresAt(), time.Now().Unix()+600)
}

// TestIssueSessionTicket_Mismatch proves the mismatch outcome: the
// metadata request tenant differs from the principal's tenant, so the
// call is refused with the single generic denial and no ticket.
func TestIssueSessionTicket_Mismatch(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestOther), joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
}

// TestIssueSessionTicket_AbsentTenant proves the absent outcome: no
// x-tenant-id metadata reaches Core, so the absent-operand rule refuses
// — even when the proto body's tenant_id names the principal's tenant
// (a client-supplied body tenant is never trusted).
func TestIssueSessionTicket_AbsentTenant(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, ""), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
}

// TestIssueSessionTicket_Roles proves the roles refusal: a principal
// with empty roles and a principal with an unknown role are both
// refused with the single generic denial and no ticket. (ValidateClaims
// itself also refuses these shapes; the handler-level check is defense
// in depth — either layer produces the same observable outcome.)
func TestIssueSessionTicket_Roles(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	for _, tc := range []struct {
		name  string
		roles []string
	}{
		{"empty roles", []string{}},
		{"unknown role", []string{"c.superuser"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := joinTicketCraftJWT(t, joinTicketTestSub, joinTicketTestTenant, tc.roles)
			resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
			joinTicketRequireDenied(t, resp, err)
		})
	}
}

// TestIssueSessionTicket_KidHS256 proves the minted ticket's shape: kid
// `join-ticket-phase1-hs256`, HS256 signature verifiable under the
// join-ticket secret, claims sub=peer_id / aud=room_id /
// tenant=principal tenant / jti fresh UUID / iat+600=exp, and the
// response expires_at equals exp.
func TestIssueSessionTicket_KidHS256(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	require.NoError(t, err)

	parser := jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}))
	parsed, err := parser.Parse(resp.GetTicket(), func(tok *jwt.Token) (any, error) {
		require.Equal(t, "HS256", tok.Method.Alg())
		return []byte(joinTicketTestSecret), nil
	})
	require.NoError(t, err, "ticket must verify under the join-ticket secret")
	require.Equal(t, "join-ticket-phase1-hs256", parsed.Header["kid"])

	claims, ok := parsed.Claims.(jwt.MapClaims)
	require.True(t, ok)
	require.Equal(t, joinTicketTestPeer, claims["sub"])
	require.Equal(t, joinTicketTestRoom, claims["aud"])
	require.Equal(t, joinTicketTestTenant, claims["tenant"])
	_, jerr := uuid.Parse(claims["jti"].(string))
	require.NoError(t, jerr, "jti must be a fresh v4 UUID per mint")
	iat := int64(claims["iat"].(float64))
	exp := int64(claims["exp"].(float64))
	require.Equal(t, int64(600), exp-iat, "TKT-207v TTL 600s")
	require.Equal(t, exp, resp.GetExpiresAt(), "response expires_at is the ticket exp")
}

// TestIssueSessionTicket_NoDefaultSecretRefuses proves fail-closed: with
// CSPRNG_JOIN_TICKET_SECRET unset, a match-outcome call refuses to mint
// (no default secret) and returns no ticket.
func TestIssueSessionTicket_NoDefaultSecretRefuses(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", "")
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
	if resp != nil {
		require.Empty(t, resp.GetTicket())
	}
}

// TestIssueSessionTicket_TenantMetadata proves the request tenant is read
// from x-tenant-id metadata and treated as authoritative: a body tenant
// naming a foreign tenant does not block a metadata match, and a body
// tenant naming the principal's tenant does not rescue a metadata
// mismatch.
func TestIssueSessionTicket_TenantMetadata(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	// Body names a foreign tenant; metadata matches the principal -> mint.
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestTenant), joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetTicket())

	// Body names the principal's tenant; metadata names another -> refuse.
	resp, err = joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestOther), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
}

// TestIssueSessionTicket_ShapeAndBearer proves the transport-shape and
// bearer refusals: nil request and empty room/peer are INVALID_ARGUMENT
// (transport shape, not a verdict); a missing or garbage bearer is the
// single generic denial with no ticket.
func TestIssueSessionTicket_ShapeAndBearer(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	ctx := joinTicketTestCtx(raw, joinTicketTestTenant)

	_, err := srv.IssueSessionTicket(ctx, nil)
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())

	_, err = joinTicketCall(t, srv, ctx, joinTicketTestTenant, "", joinTicketTestPeer)
	require.Error(t, err)
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())

	resp, err := joinTicketCall(t, srv, context.Background(), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	resp, err = joinTicketCall(t, srv, joinTicketTestCtx("not-a-jwt", joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
}

// joinTicketAuditSpy is a test spy for audit.AuditLogger recording one
// entry per Log call (action, actor, resource, option count — the
// tenant+verdict metadata rides as a WithMetadata option, per the
// audit seam; the verdict is also encoded in the action).
type joinTicketAuditSpy struct {
	calls []joinTicketAuditCall
}

type joinTicketAuditCall struct {
	Action      string
	Actor       audit.Actor
	Resource    audit.Resource
	OptionCount int
}

func (s *joinTicketAuditSpy) Log(_ context.Context, action string, actor audit.Actor, resource audit.Resource, opts ...audit.Option) error {
	s.calls = append(s.calls, joinTicketAuditCall{Action: action, Actor: actor, Resource: resource, OptionCount: len(opts)})
	return nil
}

func (s *joinTicketAuditSpy) Verify(_ context.Context, _ uuid.UUID) (bool, error) {
	return true, nil
}

// TestIssueSessionTicket_DecisionRecord proves the mint-side decision
// record: one entry per outcome with action auth.join_ticket.<verdict>,
// actor = the principal's subject, resource = the room id, and a
// metadata option attached (carrying tenant + verdict).
func TestIssueSessionTicket_DecisionRecord(t *testing.T) {
	t.Setenv("CSPRNG_JOIN_TICKET_SECRET", joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	spy := &joinTicketAuditSpy{}
	srv.Audit = spy

	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	// Match -> one minted entry.
	_, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	require.NoError(t, err)
	require.Len(t, spy.calls, 1)
	require.Equal(t, "auth.join_ticket.minted", spy.calls[0].Action)
	require.Equal(t, joinTicketTestSub, spy.calls[0].Actor.ID)
	require.Equal(t, joinTicketTestRoom, spy.calls[0].Resource.ID)
	require.Positive(t, spy.calls[0].OptionCount, "metadata carrying tenant + verdict must be attached")

	// Mismatch -> one denied entry.
	spy.calls = nil
	_, err = joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestOther), joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
	require.Error(t, err)
	require.Len(t, spy.calls, 1)
	require.Equal(t, "auth.join_ticket.denied", spy.calls[0].Action)
	require.Equal(t, joinTicketTestSub, spy.calls[0].Actor.ID)
	require.Equal(t, joinTicketTestRoom, spy.calls[0].Resource.ID)
	require.Positive(t, spy.calls[0].OptionCount)

	// Absent request tenant -> one denied entry.
	spy.calls = nil
	_, err = joinTicketCall(t, srv, joinTicketTestCtx(raw, ""), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	require.Error(t, err)
	require.Len(t, spy.calls, 1)
	require.Equal(t, "auth.join_ticket.denied", spy.calls[0].Action)
	require.Equal(t, joinTicketTestSub, spy.calls[0].Actor.ID)
	require.Equal(t, joinTicketTestRoom, spy.calls[0].Resource.ID)
	require.Positive(t, spy.calls[0].OptionCount)
}
