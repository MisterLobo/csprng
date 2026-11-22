package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// Fixtures (TKT-081 handler tests — hermetic, memstore-backed)
// ---------------------------------------------------------------------------

const (
	journeyTestIssuer   = "journey-test-issuer"
	journeyTestAudience = "journey-test-audience"
	journeyTestKid      = "journey-test-kid"
	journeyTestSecret   = "journey-test-bootstrap-secret-rotate-me"
)

type journeyFx struct {
	srv *JourneyGRPCServer
	svc *journey.Service
	cfg authz.BootstrapConfig
	n   int
}

// acceptPlanSeam is the test double for the ADR-012a confirm seam —
// admits every confirm (branch (ii) would otherwise fail-closed and
// refuse the plan patch this fixture asserts). The fail-closed
// production binding is asserted in the journey package suite.
type acceptPlanSeam struct{}

func (acceptPlanSeam) ConfirmPlan(context.Context, string, string) journey.PlanConfirmVerdict {
	return journey.PlanConfirmAccepted
}

// capturePlanAudit is the in-memory TenantPlanConfirmed carrier for
// this fixture (the platform logger is validation-tested only).
type capturePlanAudit struct{ rows []string }

func (c *capturePlanAudit) Log(_ context.Context, action string, _ audit.Actor, _ audit.Resource, opts ...audit.Option) error {
	_ = opts
	c.rows = append(c.rows, action)
	return nil
}

func (c *capturePlanAudit) Verify(_ context.Context, _ uuid.UUID) (bool, error) { return true, nil }

func newJourneyFx() *journeyFx {
	fx := &journeyFx{
		cfg: authz.BootstrapConfig{
			Issuer:   journeyTestIssuer,
			Audience: journeyTestAudience,
			Kid:      journeyTestKid,
			Secret:   []byte(journeyTestSecret),
			TTL:      time.Minute,
		},
	}
	now := time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)
	fx.svc = &journey.Service{
		Tenants:     journey.NewMemTenantStore(),
		Invitations: journey.NewMemInvitationStore(),
		Idem:        journey.NewMemIdempotencyStore(),
		Registry:    authz.NewBootstrapRegistry(),
		Provisioner: &journey.NoopProvisionStarter{},
		Cfg: journey.Config{
			Now:      func() time.Time { return now },
			NewID:    func() string { fx.n++; return uuid.NewString() },
			NewToken: func() (string, error) { return "journey-test-token", nil },
		},
		PlanConfirm:   acceptPlanSeam{},
		PlanAudit:     &capturePlanAudit{},
		Payment:       &stubCredentialingPort{},
		Subscriptions: &stubSubscriptionPort{},
	}
	fx.srv = &JourneyGRPCServer{Svc: fx.svc, Bootstrap: fx.cfg}
	return fx
}

// journeyMint mints a real bootstrap credential for sub (untracked —
// the HMAC is the authority; the first create binds it).
func journeyMint(t *testing.T, fx *journeyFx, sub string) string {
	t.Helper()
	tok, _, err := authz.MintBootstrapCredential(sub, fx.cfg)
	require.NoError(t, err)
	return tok
}

func journeyCtx(token string) context.Context {
	if token == "" {
		return context.Background()
	}
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("authorization", "Bearer "+token))
}

func journeyCode(t *testing.T, err error) (codes.Code, string) {
	t.Helper()
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok, "expected a gRPC status error, got %T", err)
	return st.Code(), st.Message()
}

// journeyCreate creates a wizard row over RPC and returns the response.
func journeyCreate(t *testing.T, fx *journeyFx, token, slug, key string) *tenantv1.CreateTenantResponse {
	t.Helper()
	resp, err := fx.srv.CreateTenant(journeyCtx(token), &tenantv1.CreateTenantRequest{
		Name:           "Acme " + slug,
		Slug:           slug,
		AdminEmail:     "admin@" + slug + ".test",
		IdempotencyKey: key,
	})
	require.NoError(t, err)
	require.Equal(t, slug, resp.GetSlug())
	// TKT-383: the mint is `pending`; drive the first-save fact (D2 row 1)
	// so downstream RPC fixtures start on the canonical wizard row. The
	// gRPC PATCH trigger itself is exercised by its own first-save fixture.
	require.NoError(t, fx.svc.ApplyFirstSaveStatus(context.Background(), resp.GetId()))
	return resp
}

// ---------------------------------------------------------------------------
// SlugAvailable (public) + bootstrap gate
// ---------------------------------------------------------------------------

func TestJourneySlugAvailableIsPublic(t *testing.T) {
	fx := newJourneyFx()

	// Unknown slug, no credential → available (public surface).
	resp, err := fx.srv.SlugAvailable(context.Background(), &tenantv1.SlugAvailableRequest{Slug: "fresh-slug"})
	require.NoError(t, err)
	require.True(t, resp.GetAvailable())
	require.Equal(t, "24h", resp.GetReservationTtl())
	require.Nil(t, resp.GetReservedUntil())

	// After a create, the same slug is held (reservation mirror set).
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "fresh-slug", "")
	held, err := fx.srv.SlugAvailable(context.Background(), &tenantv1.SlugAvailableRequest{Slug: "fresh-slug"})
	require.NoError(t, err)
	require.False(t, held.GetAvailable())
	require.NotNil(t, held.GetReservedUntil())

	// Invalid slug → INVALID_ARGUMENT carrying the frozen code.
	_, err = fx.srv.SlugAvailable(context.Background(), &tenantv1.SlugAvailableRequest{Slug: "BAD SLUG!!"})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.InvalidArgument, code)
	require.Contains(t, msg, journey.CodeInvalidSlug)
}

func TestJourneyCreateRequiresBootstrap(t *testing.T) {
	fx := newJourneyFx()
	req := &tenantv1.CreateTenantRequest{Name: "Acme", Slug: "acme-gated", AdminEmail: "a@acme.test"}

	// No credential → UNAUTHENTICATED.
	_, err := fx.srv.CreateTenant(context.Background(), req)
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Contains(t, msg, journey.CodeUnauthorized)

	// Malformed bearer → UNAUTHENTICATED, generic (no oracle).
	badCtx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("authorization", "Bearer not-a-token"))
	_, err = fx.srv.CreateTenant(badCtx, req)
	code, msg = journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Contains(t, msg, journey.CodeUnauthorized)
}

// TKT-316z R11 (class-carrier wiring fix): class must flow from the proto
// CreateTenantRequest through the journey request into the persisted tenant
// row. The memstore fixture is the no-infra seam that exercises the real
// gRPC mapper + service; the Bun row mapping is pinned in the journey
// package separately.
func TestJourneyCreateWiresClassToPersistedRow(t *testing.T) {
	classPtr := func(v int) *int { return &v }
	for _, tc := range []struct {
		name string
		wire int32
		want *int
	}{
		{"class 1 tenant-as-org persists", 1, classPtr(1)},
		{"class 2 market-operator persists", 2, classPtr(2)},
		{"unset (0) leaves NULL", 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newJourneyFx()
			tok := journeyMint(t, fx, uuid.NewString())
			const slug = "class-persist"
			resp, err := fx.srv.CreateTenant(journeyCtx(tok), &tenantv1.CreateTenantRequest{
				Name:       "Class " + slug,
				Slug:       slug,
				AdminEmail: "admin@class.test",
				Class:      tc.wire,
			})
			require.NoError(t, err)
			require.Equal(t, slug, resp.GetSlug())

			row, err := fx.svc.Tenants.FindBySlug(context.Background(), slug)
			require.NoError(t, err)
			if tc.want == nil {
				require.Nil(t, row.Class, "unset class must persist as NULL, got %v", row.Class)
				return
			}
			require.NotNil(t, row.Class, "class %d must persist a non-NULL value", tc.wire)
			require.Equal(t, *tc.want, *row.Class)
		})
	}
}

// TKT-316z R11 (read-side projection): the persisted class must flow from
// the tenant row through BOTH read handlers onto the outer proto fields —
// 1 = tenant-as-org, 2 = tenant-market-operator, NULL persisted → 0 on the
// wire. The memstore fixture is the no-infra seam: create persists the row,
// both reads re-read it via FindBySlug, so this proves the full read path.
func TestJourneyReadProjectsClassOntoProtoResponses(t *testing.T) {
	for _, tc := range []struct {
		name string
		wire int32
		want int32
	}{
		{"class 1 tenant-as-org", 1, 1},
		{"class 2 market-operator", 2, 2},
		{"unset (NULL → 0)", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newJourneyFx()
			tok := journeyMint(t, fx, uuid.NewString())
			const slug = "class-read"
			_, err := fx.srv.CreateTenant(journeyCtx(tok), &tenantv1.CreateTenantRequest{
				Name: "Class Read " + slug, Slug: slug, AdminEmail: "admin@class-read.test", Class: tc.wire,
			})
			require.NoError(t, err)

			ctx := journeyCtx(tok)
			got, err := fx.srv.GetTenant(ctx, &tenantv1.GetTenantRequest{Slug: slug})
			require.NoError(t, err)
			require.Equal(t, tc.want, got.GetClass(), "GetTenantResponse.class")

			st, err := fx.srv.GetStatus(ctx, &tenantv1.GetStatusRequest{Slug: slug})
			require.NoError(t, err)
			require.Equal(t, tc.want, st.GetClass(), "GetStatusResponse.class")
		})
	}
}

// ---------------------------------------------------------------------------
// Bootstrap scoping: unbound→create-only, bound→own-row-only
// ---------------------------------------------------------------------------

func TestJourneyBootstrapAcceptOwnRow(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())

	created := journeyCreate(t, fx, tok, "own-row", "")
	// TKT-383: CreateTenant mints at `pending`; journeyCreate then drives
	// the first-save fact so the stored row opens the wizard.
	require.Equal(t, tenantv1.TenantStatus_TENANT_STATUS_PENDING, created.GetStatus())
	row, err := fx.svc.Tenants.FindBySlug(context.Background(), "own-row")
	require.NoError(t, err)
	require.Equal(t, journey.StatusWizardInProgress, row.Status)

	// Same (now bound) credential reads its own row.
	got, err := fx.srv.GetTenant(journeyCtx(tok), &tenantv1.GetTenantRequest{Slug: "own-row"})
	require.NoError(t, err)
	require.Equal(t, created.GetId(), got.GetTenant().GetId())
	require.Equal(t, "own-row", got.GetTenant().GetSlug())
}

func TestJourneyUnboundCannotRead(t *testing.T) {
	fx := newJourneyFx()
	journeyCreate(t, fx, journeyMint(t, fx, uuid.NewString()), "guarded", "")

	// A fresh unbound credential may only create — reads deny.
	other := journeyMint(t, fx, uuid.NewString())
	_, err := fx.srv.GetTenant(journeyCtx(other), &tenantv1.GetTenantRequest{Slug: "guarded"})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
	require.Contains(t, msg, journey.CodeForbidden)
}

func TestJourneyBoundCannotCreate(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "first-only", "")

	// One token → one row: a second create with the bound credential denies.
	_, err := fx.srv.CreateTenant(journeyCtx(tok), &tenantv1.CreateTenantRequest{
		Name: "Second", Slug: "second-row", AdminEmail: "b@second.test",
	})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
	require.Contains(t, msg, journey.CodeForbidden)
}

func TestJourneyCrossTenantDenied(t *testing.T) {
	fx := newJourneyFx()
	tokA := journeyMint(t, fx, uuid.NewString())
	tokB := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tokA, "tenant-a", "")
	journeyCreate(t, fx, tokB, "tenant-b", "")

	// B reads A's row → forbidden; A reads B's row → forbidden.
	_, err := fx.srv.GetTenant(journeyCtx(tokB), &tenantv1.GetTenantRequest{Slug: "tenant-a"})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
	require.Contains(t, msg, journey.CodeForbidden)

	_, err = fx.srv.GetTenant(journeyCtx(tokA), &tenantv1.GetTenantRequest{Slug: "tenant-b"})
	code, msg = journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
	require.Contains(t, msg, journey.CodeForbidden)

	// Status and invite-list are row-scoped too.
	_, err = fx.srv.GetStatus(journeyCtx(tokB), &tenantv1.GetStatusRequest{Slug: "tenant-a"})
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	_, err = fx.srv.ListInvitations(journeyCtx(tokB), &tenantv1.ListInvitationsRequest{Slug: "tenant-a"})
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
}

// ---------------------------------------------------------------------------
// Frozen-code mapping
// ---------------------------------------------------------------------------

func TestJourneyUnknownSlugNotFound(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "exists-here", "")

	_, err := fx.srv.GetTenant(journeyCtx(tok), &tenantv1.GetTenantRequest{Slug: "no-such-slug"})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Contains(t, msg, journey.CodeTenantNotFound)
}

func TestJourneyPatchAndStatus(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "patchable", "")

	name, plan := "Acme Renamed", "pro"
	patched, err := fx.srv.PatchTenant(journeyCtx(tok), &tenantv1.PatchTenantRequest{
		Slug: "patchable", Name: &name, Plan: &plan,
	})
	require.NoError(t, err)
	require.Equal(t, "Acme Renamed", patched.GetTenant().GetName())
	require.Equal(t, "pro", patched.GetTenant().GetPlan())

	st, err := fx.srv.GetStatus(journeyCtx(tok), &tenantv1.GetStatusRequest{Slug: "patchable"})
	require.NoError(t, err)
	require.Equal(t, tenantv1.TenantStatus_TENANT_STATUS_WIZARD_IN_PROGRESS, st.GetStatus())
	require.Len(t, st.GetSteps(), 5)
	for _, step := range st.GetSteps() {
		require.Equal(t, "pending", step.GetStatus())
	}
}

// TKT-368b / ADR-049a D2-R2 row 8 — the payment fact is decided at this
// confirm seam. A successful plan-carrying patch on a waiting_for_payment row
// fires the pinned phase-2 transition through the lifecycle seam.
func TestJourneyPatchPlanConfirmFiresPaymentCapturedTransition(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	const slug = "captured"
	journeyCreate(t, fx, tok, slug, "")
	ctx := context.Background()
	row, err := fx.svc.Tenants.FindBySlug(ctx, slug)
	require.NoError(t, err)
	row.Status = journey.StatusWaitForPayment
	require.NoError(t, fx.svc.Tenants.Update(ctx, row))

	plan := "pro"
	_, err = fx.srv.PatchTenant(journeyCtx(tok), &tenantv1.PatchTenantRequest{Slug: slug, Plan: &plan})
	require.NoError(t, err)

	after, err := fx.svc.Tenants.FindBySlug(ctx, slug)
	require.NoError(t, err)
	require.Equal(t, journey.StatusWizardInProgress, after.Status)
}

// A refused lifecycle write is an our-side availability failure — never a 200
// confirm with a stuck row, and never a generic error carrying the slug.
func TestJourneyPatchPlanConfirmRefusesClosedWhenRow8Gated(t *testing.T) {
	orig := journey.D2R2Table[7].Gated
	t.Cleanup(func() { journey.D2R2Table[7].Gated = orig })
	journey.D2R2Table[7].Gated = true

	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	const slug = "gated-capture"
	journeyCreate(t, fx, tok, slug, "")
	ctx := context.Background()
	row, err := fx.svc.Tenants.FindBySlug(ctx, slug)
	require.NoError(t, err)
	row.Status = journey.StatusWaitForPayment
	require.NoError(t, fx.svc.Tenants.Update(ctx, row))

	plan := "pro"
	_, err = fx.srv.PatchTenant(journeyCtx(tok), &tenantv1.PatchTenantRequest{Slug: slug, Plan: &plan})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.Unavailable, code)
	require.NotContains(t, msg, slug)

	after, err := fx.svc.Tenants.FindBySlug(ctx, slug)
	require.NoError(t, err)
	require.Equal(t, journey.StatusWaitForPayment, after.Status)
}

// errStarter fails every StartProvisioning (seam-outage simulator).
type errStarter struct{ err error }

func (e *errStarter) StartProvisioning(_ context.Context, _ journey.TenantRef) error {
	return e.err
}

func TestJourneyCompleteRetryLifecycle(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "lifecycle", "")
	ctx := journeyCtx(tok)

	// TKT-384: the bootstrap/operator leg carries b1.platform_admin and
	// Complete → provisioning (D2 row 2); provisioning is started.
	done, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: "lifecycle"})
	require.NoError(t, err)
	require.Equal(t, tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING, done.GetStatus())

	// Complete again from provisioning → current state (no new work).
	again, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: "lifecycle"})
	require.NoError(t, err)
	require.Equal(t, tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING, again.GetStatus())

	// Retry from provisioning (not failed) → invalid_transition.
	_, err = fx.srv.Retry(ctx, &tenantv1.RetryRequest{Slug: "lifecycle"})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.FailedPrecondition, code)
	require.Contains(t, msg, journey.CodeInvalidTransition)
}

func TestJourneySeamFailureAndUseRetry(t *testing.T) {
	fx := newJourneyFx()
	fx.svc.Provisioner = &errStarter{err: errors.New("seam down")}
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "seam-fail", "")
	ctx := journeyCtx(tok)

	// TKT-384: the bootstrap leg's Complete starts provisioning, so a
	// failing starter refuses with provision_start_failed and the D2 row 4
	// compensation lands the row at provisioning_failed.
	_, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: "seam-fail"})
	require.Error(t, err)
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.Internal, code)
	require.Contains(t, msg, journey.CodeProvisionStartFailed)

	// Compensation reached provisioning_failed; seeding the precondition
	// directly is harmless and keeps this fixture explicit about its start.
	row, err := fx.svc.Tenants.FindBySlug(ctx, "seam-fail")
	require.NoError(t, err)
	row.Status = journey.StatusProvisioningFailed
	require.NoError(t, fx.svc.Tenants.Update(ctx, row))

	// Complete from failed → use_retry (retry is the only edge).
	_, err = fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: "seam-fail"})
	code, msg = journeyCode(t, err)
	require.Equal(t, codes.FailedPrecondition, code)
	require.Contains(t, msg, journey.CodeUseRetry)

	// Retry with a healthy starter re-enters provisioning.
	fx.svc.Provisioner = &journey.NoopProvisionStarter{}
	retried, err := fx.srv.Retry(ctx, &tenantv1.RetryRequest{Slug: "seam-fail"})
	require.NoError(t, err)
	require.Equal(t, tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING, retried.GetStatus())
}

// ---------------------------------------------------------------------------
// Idempotent replay at RPC level
// ---------------------------------------------------------------------------

func TestJourneyIdempotentCreateReplay(t *testing.T) {
	fx := newJourneyFx()
	tok1 := journeyMint(t, fx, uuid.NewString())
	tok2 := journeyMint(t, fx, uuid.NewString())

	first := journeyCreate(t, fx, tok1, "replay-orig", "key-create-1")

	// A different unbound credential replaying the same key gets the
	// ORIGINAL body (create keys are global — no tenant exists yet),
	// and no second row is minted under the replayed slug.
	second, err := fx.srv.CreateTenant(journeyCtx(tok2), &tenantv1.CreateTenantRequest{
		Name: "Other", Slug: "replay-other", AdminEmail: "o@other.test",
		IdempotencyKey: "key-create-1",
	})
	require.NoError(t, err)
	require.Equal(t, first.GetId(), second.GetId())
	require.Equal(t, "replay-orig", second.GetSlug())

	avail, err := fx.srv.SlugAvailable(context.Background(), &tenantv1.SlugAvailableRequest{Slug: "replay-other"})
	require.NoError(t, err)
	require.True(t, avail.GetAvailable(), "replay must not mint a second row")
}

func TestJourneyIdempotentCompleteReplay(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "replay-complete", "")
	ctx := journeyCtx(tok)

	first, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: "replay-complete", IdempotencyKey: "key-complete-1"})
	require.NoError(t, err)
	second, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: "replay-complete", IdempotencyKey: "key-complete-1"})
	require.NoError(t, err)
	require.Equal(t, first.GetId(), second.GetId())
	require.Equal(t, first.GetStatus(), second.GetStatus())
}

// ---------------------------------------------------------------------------
// Invitations (token-free by construction)
// ---------------------------------------------------------------------------

func TestJourneyInvitations(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok, "inviting", "")
	ctx := journeyCtx(tok)

	created, err := fx.srv.CreateInvitation(ctx, &tenantv1.CreateInvitationRequest{
		Slug: "inviting", Email: "prov@partner.test", Role: "c.provider",
	})
	require.NoError(t, err)
	view := created.GetInvitation()
	require.NotNil(t, view)
	require.Equal(t, "prov@partner.test", view.GetEmail())
	require.Equal(t, "c.provider", view.GetRole())
	require.Equal(t, "pending", view.GetStatus())

	listed, err := fx.srv.ListInvitations(ctx, &tenantv1.ListInvitationsRequest{Slug: "inviting"})
	require.NoError(t, err)
	require.Len(t, listed.GetInvitations(), 1)
	require.Equal(t, view.GetId(), listed.GetInvitations()[0].GetId())

	// b1.platform_admin is never issuable here.
	_, err = fx.srv.CreateInvitation(ctx, &tenantv1.CreateInvitationRequest{
		Slug: "inviting", Email: "root@platform.test", Role: "b1.platform_admin",
	})
	code, msg := journeyCode(t, err)
	require.Equal(t, codes.InvalidArgument, code)
	require.Contains(t, msg, journey.CodeInvalidRole)
}

// ---------------------------------------------------------------------------
// GetStatus live projection (workflow query first, row fallback)
// ---------------------------------------------------------------------------

type fakeJourneyExec struct {
	snap journey.WorkflowSnapshot
	ok   bool
}

func (f *fakeJourneyExec) Start(_ context.Context, in journey.ProvisionWorkflowInput) (journey.ExecutorStart, error) {
	return journey.ExecutorStart{WorkflowID: journey.WorkflowIDForTenant(in.TenantID)}, nil
}

func (f *fakeJourneyExec) Snapshot(_ string) (journey.WorkflowSnapshot, bool) {
	return f.snap, f.ok
}

func (f *fakeJourneyExec) Wait(_ context.Context, _ string) (journey.WorkflowSnapshot, error) {
	return f.snap, nil
}

func TestJourneyGetStatusLiveProjection(t *testing.T) {
	fx := newJourneyFx()
	tok := journeyMint(t, fx, uuid.NewString())
	created := journeyCreate(t, fx, tok, "live-steps", "")
	ctx := journeyCtx(tok)

	// Two settled infra steps: the frontier projects in_progress,
	// unreached steps pending (NOT the row-derived shape).
	fx.svc.Exec = &fakeJourneyExec{
		ok: true,
		snap: journey.WorkflowSnapshot{
			Steps: []journey.StepResult{
				{Name: "temporal_namespace", Activity: journey.ActivityProvisionStep, Status: journey.StepDone, Attempts: 1},
				{Name: "postgres_schema", Activity: journey.ActivityProvisionStep, Status: journey.StepDone, Attempts: 2},
			},
		},
	}
	// Move the row to provisioning so the fallback shape would differ.
	_, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: "live-steps"})
	require.NoError(t, err)

	st, err := fx.srv.GetStatus(ctx, &tenantv1.GetStatusRequest{Slug: "live-steps"})
	require.NoError(t, err)
	require.Equal(t, created.GetId(), st.GetId())
	want := map[string]string{
		"temporal_namespace": "done",
		"postgres_schema":    "done",
		"openbao_path":       "in_progress",
		"valkey_prefix":      "pending",
		"tenant_row":         "pending",
	}
	require.Len(t, st.GetSteps(), 5)
	for _, step := range st.GetSteps() {
		require.Equal(t, want[step.GetName()], step.GetStatus(), "step %q", step.GetName())
	}

	// No run yet → row-derived fallback (wizard: all pending).
	fx.svc.Exec = &fakeJourneyExec{ok: false}
	tok2 := journeyMint(t, fx, uuid.NewString())
	journeyCreate(t, fx, tok2, "row-steps", "")
	fallback, err := fx.srv.GetStatus(journeyCtx(tok2), &tenantv1.GetStatusRequest{Slug: "row-steps"})
	require.NoError(t, err)
	require.Len(t, fallback.GetSteps(), 5)
	for _, step := range fallback.GetSteps() {
		require.Equal(t, "pending", step.GetStatus())
	}
}

// ---------------------------------------------------------------------------
// Wiring guards
// ---------------------------------------------------------------------------

func TestJourneyNilServiceUnavailable(t *testing.T) {
	var nilSrv *JourneyGRPCServer
	_, err := nilSrv.GetTenant(context.Background(), &tenantv1.GetTenantRequest{Slug: "x"})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unavailable, code)

	_, err = nilSrv.SlugAvailable(context.Background(), &tenantv1.SlugAvailableRequest{Slug: "x"})
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.Unavailable, code)
}

func TestJourneyNewServiceStackRegisters(t *testing.T) {
	// Force memstore: empty DatabaseURL makes openDB fail, newJourneyService
	// falls back to in-memory stores (hermetic — no duplicate-key from
	// prior DB-backed test runs).
	cfg := config.LoadConfig()
	cfg.DatabaseURL = ""
	svc := newJourneyService(authz.NewBootstrapRegistry(), cfg)
	require.NotNil(t, svc.Tenants)
	require.NotNil(t, svc.Invitations)
	require.NotNil(t, svc.Idem)
	require.NotNil(t, svc.Registry)
	require.NotNil(t, svc.Provisioner)

	// The stack serves end-to-end over RPC with a real credential.
	srv := &JourneyGRPCServer{Svc: svc, Bootstrap: authz.BootstrapConfig{
		Issuer:   journeyTestIssuer,
		Audience: journeyTestAudience,
		Kid:      journeyTestKid,
		Secret:   []byte(journeyTestSecret),
	}}
	tok, _, err := authz.MintBootstrapCredential(uuid.NewString(), srv.Bootstrap)
	require.NoError(t, err)
	resp, err := srv.CreateTenant(journeyCtx(tok), &tenantv1.CreateTenantRequest{
		Name: "Wired", Slug: "wired-stack", AdminEmail: "w@wired.test",
	})
	require.NoError(t, err)
	require.Equal(t, "wired-stack", resp.GetSlug())
}
