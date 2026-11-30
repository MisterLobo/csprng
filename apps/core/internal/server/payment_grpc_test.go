package server

// Payment-RPC handler tests (TKT-316g): the tenant-admin assertion
// path, the role gate, the stage window at the core boundary, the
// mask-only projection on the wire, and the honest backend-absent
// posture. Hermetic: in-memory directory/identity stores and memstore
// journey service; no database.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/payments"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

// stubCredentialingPort mirrors internal/journey's stub: records calls,
// canned results. Lives here because journey's stub is package-private.
type stubCredentialingPort struct {
	getOrCreateCalls    []payments.GetOrCreateCustomerRequest
	createSetupIntents  []payments.CreateSetupIntentRequest
	saves               []payments.SavePaymentMethodRequest
	updateCustomerCalls []payments.UpdateCustomerDetailsRequest
}

func (p *stubCredentialingPort) GetOrCreateCustomer(_ context.Context, req payments.GetOrCreateCustomerRequest) (payments.GetOrCreateCustomerResult, error) {
	p.getOrCreateCalls = append(p.getOrCreateCalls, req)
	return payments.GetOrCreateCustomerResult{CustomerRef: "cus_grpc_4242"}, nil
}

func (p *stubCredentialingPort) CreateSetupIntent(_ context.Context, req payments.CreateSetupIntentRequest) (payments.CreateSetupIntentResult, error) {
	p.createSetupIntents = append(p.createSetupIntents, req)
	return payments.CreateSetupIntentResult{
		SetupIntentRef: "seti_grpc_4242",
		ClientSecret:   "seti_grpc_4242_secret_test",
		Status:         "requires_payment_method",
	}, nil
}

func (p *stubCredentialingPort) SavePaymentMethod(_ context.Context, req payments.SavePaymentMethodRequest) (payments.SavePaymentMethodResult, error) {
	p.saves = append(p.saves, req)
	return payments.SavePaymentMethodResult{PaymentMethodRef: req.PaymentMethodRef, CustomerRef: req.CustomerRef}, nil
}

func (p *stubCredentialingPort) UpdateCustomerDetailsFromConfirmationToken(_ context.Context, req payments.UpdateCustomerDetailsRequest) (payments.UpdateCustomerDetailsResult, error) {
	p.updateCustomerCalls = append(p.updateCustomerCalls, req)
	return payments.UpdateCustomerDetailsResult{CustomerRef: req.CustomerRef}, nil
}

func (p *stubCredentialingPort) CreateShellCustomer(_ context.Context, req payments.CreateShellCustomerRequest) (payments.CreateShellCustomerResult, error) {
	return payments.CreateShellCustomerResult{CustomerRef: "cus_grpc_shell_4242"}, nil
}

// stubSubscriptionPort records fire calls against the plan cell.
type stubSubscriptionPort struct {
	creates     []payments.CreateSubscriptionRequest
	swaps       []payments.UpdateSubscriptionPlanRequest
	statusCalls []payments.SubscriptionStatusRequest
}

func (p *stubSubscriptionPort) CreateSubscription(_ context.Context, req payments.CreateSubscriptionRequest) (payments.CreateSubscriptionResult, error) {
	p.creates = append(p.creates, req)
	return payments.CreateSubscriptionResult{SubscriptionRef: "sub_grpc_4242", Status: "active"}, nil
}

func (p *stubSubscriptionPort) UpdateSubscriptionPlan(_ context.Context, req payments.UpdateSubscriptionPlanRequest) (payments.UpdateSubscriptionPlanResult, error) {
	p.swaps = append(p.swaps, req)
	return payments.UpdateSubscriptionPlanResult{SubscriptionRef: req.SubscriptionRef, Status: "active"}, nil
}

func (p *stubSubscriptionPort) CancelSubscription(_ context.Context, _ payments.CancelSubscriptionRequest) (payments.CancelSubscriptionResult, error) {
	return payments.CancelSubscriptionResult{SubscriptionRef: "sub_grpc_4242", Status: "canceled"}, nil
}

func (p *stubSubscriptionPort) SubscriptionStatus(_ context.Context, req payments.SubscriptionStatusRequest) (payments.SubscriptionStatusResult, error) {
	p.statusCalls = append(p.statusCalls, req)
	return payments.SubscriptionStatusResult{
		SubscriptionRef: req.SubscriptionRef,
		Status:          "active",
		CustomerRef:     "cus_grpc_sub_4242",
	}, nil
}

func (p *stubSubscriptionPort) CreateUnactivatedSubscription(_ context.Context, req payments.CreateUnactivatedSubscriptionRequest) (payments.CreateUnactivatedSubscriptionResult, error) {
	return payments.CreateUnactivatedSubscriptionResult{
		SubscriptionRef: "sub_grpc_shell_4242",
		Status:          payments.SubscriptionIncomplete,
		FirstInvoiceRef: "in_grpc_shell_4242", // Stripe's auto-created first Invoice
	}, nil
}

func (p *stubSubscriptionPort) PaySubscriptionInvoice(_ context.Context, req payments.PaySubscriptionInvoiceRequest) (payments.PaySubscriptionInvoiceResult, error) {
	return payments.PaySubscriptionInvoiceResult{
		SubscriptionRef: req.SubscriptionRef,
		InvoiceRef:      "in_grpc_shell_4242",
		Status:          payments.InvoicePaid,
	}, nil
}

// paymentAssertionFx is a journey fixture wired for the tenant-admin
// assertion path with stub payment seams injected.
type paymentAssertionFx struct {
	journeyFx
	pay       *stubCredentialingPort
	sub       *stubSubscriptionPort
	directory *authz.InMemoryTenantDirectory
	ident     *authz.InMemoryTenantIdentityStore
	repo      *authz.InMemoryMembershipRepository
	blind     *stubBlindIndexer
	anchor    uuid.UUID
	tenantIDs map[string]uuid.UUID
}

func newPaymentAssertionFx(t *testing.T) *paymentAssertionFx {
	t.Helper()
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_SECRET", "tenant-admin-assertion-integration-secret")

	fx := &paymentAssertionFx{
		pay: &stubCredentialingPort{},
		sub: &stubSubscriptionPort{},
	}
	fx.cfg = authz.BootstrapConfig{
		Issuer:   journeyTestIssuer,
		Audience: journeyTestAudience,
		Kid:      journeyTestKid,
		Secret:   []byte(journeyTestSecret),
		TTL:      time.Minute,
	}
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	fx.svc = &journey.Service{
		Tenants:       journey.NewMemTenantStore(),
		Invitations:   journey.NewMemInvitationStore(),
		Idem:          journey.NewMemIdempotencyStore(),
		Registry:      authz.NewBootstrapRegistry(),
		Provisioner:   &journey.NoopProvisionStarter{},
		Payment:       fx.pay,
		Subscriptions: fx.sub,
		Cfg: journey.Config{
			Now:      func() time.Time { return now },
			NewID:    func() string { fx.n++; return uuid.NewString() },
			NewToken: func() (string, error) { return "payment-assertion-test-token", nil },
		},
	}
	fx.ident = authz.NewInMemoryTenantIdentityStore()
	fx.repo = authz.NewInMemoryMembershipRepository()
	fx.repo.TenantIdent = fx.ident
	fx.blind = &stubBlindIndexer{}
	fx.anchor = uuid.New()
	fx.tenantIDs = map[string]uuid.UUID{}
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@pay.example")

	fx.srv = &JourneyGRPCServer{
		Svc:                      fx.svc,
		Bootstrap:                fx.cfg,
		TenantAssertionDirectory: fx.reseedDirectory(),
		TenantAssertionIndexer:   fx.blind,
		TenantAssertionAnchors:   fx.repo,
		TenantAssertionRoles:     fx.repo,
	}
	return fx
}

func (fx *paymentAssertionFx) reseedDirectory() *authz.InMemoryTenantDirectory {
	d := authz.NewInMemoryTenantDirectory()
	for slug, id := range fx.tenantIDs {
		d.SeedTenant(slug, id, true)
	}
	fx.directory = d
	return d
}

func (fx *paymentAssertionFx) createTenant(t *testing.T, slug string) uuid.UUID {
	t.Helper()
	token := journeyMint(t, &fx.journeyFx, uuid.NewString())
	resp := journeyCreate(t, &fx.journeyFx, token, slug, "idem-"+slug+"-"+uuid.NewString())
	id, err := uuid.Parse(resp.GetId())
	require.NoError(t, err)
	fx.tenantIDs[slug] = id
	fx.srv.TenantAssertionDirectory = fx.reseedDirectory()
	return id
}

func (fx *paymentAssertionFx) channelFor(t *testing.T, slug string) authz.TenantChannel {
	t.Helper()
	ch, err := authz.ResolveTenantChannel(context.Background(), fx.directory, slug)
	require.NoError(t, err)
	return ch
}

func (fx *paymentAssertionFx) grantRole(t *testing.T, slug string, roles ...authz.Role) {
	t.Helper()
	ch := fx.channelFor(t, slug)
	derived, err := authz.DeriveTenantUserID(fx.anchor, ch)
	require.NoError(t, err)
	fx.ident.SeedTenantRolesForTest(ch, derived, roles...)
}

func (fx *paymentAssertionFx) setStatus(t *testing.T, slug string, status journey.TenantStatus) {
	t.Helper()
	ctx := context.Background()
	row, err := fx.svc.Tenants.FindBySlug(ctx, slug)
	require.NoError(t, err)
	row.Status = status
	require.NoError(t, fx.svc.Tenants.Update(ctx, row))
}

func (fx *paymentAssertionFx) setPlan(t *testing.T, slug, plan string) {
	t.Helper()
	ctx := context.Background()
	row, err := fx.svc.Tenants.FindBySlug(ctx, slug)
	require.NoError(t, err)
	row.Plan = plan
	require.NoError(t, fx.svc.Tenants.Update(ctx, row))
}

// setSubscription anchors the ADR-027b shell subscription, so SavePaymentMethod
// takes the live attach/swap path (the no-sub branch now fails closed).
func (fx *paymentAssertionFx) setSubscription(t *testing.T, slug, subID string) {
	t.Helper()
	ctx := context.Background()
	row, err := fx.svc.Tenants.FindBySlug(ctx, slug)
	require.NoError(t, err)
	row.SubscriptionID = &subID
	require.NoError(t, fx.svc.Tenants.Update(ctx, row))
}

func TestPaymentRPCsTenantAdminInWindowHappyPath(t *testing.T) {
	fx := newPaymentAssertionFx(t)
	tid := fx.createTenant(t, "ggwp-pay")
	fx.grantRole(t, "ggwp-pay", authz.Role("b2.org_admin"))
	fx.setPlan(t, "ggwp-pay", "Pro")
	fx.setSubscription(t, "ggwp-pay", "sub_grpc_existing")

	ctx := assertionCtx(mintTenantAssertion(t, tid, "ggwp-pay", "admin@pay.example", "b2.org_admin"))

	si, err := fx.srv.CreatePaymentSetupIntent(ctx, &tenantv1.CreatePaymentSetupIntentRequest{Slug: "ggwp-pay", IdempotencyKey: stringPtr("grpc-key-1")})
	require.NoError(t, err)
	require.Equal(t, "seti_grpc_4242_secret_test", si.GetClientSecret())

	saved, err := fx.srv.SavePaymentMethod(ctx, &tenantv1.SavePaymentMethodRequest{Slug: "ggwp-pay", PaymentMethodId: "pm_grpc_001", IdempotencyKey: stringPtr("grpc-key-1")})
	require.NoError(t, err)
	require.True(t, saved.GetSaved())

	// The wire projection: payment_method_present == true, and the
	// pm id never appears in the marshaled response bytes.
	out, err := fx.srv.GetTenant(ctx, &tenantv1.GetTenantRequest{Slug: "ggwp-pay"})
	require.NoError(t, err)
	require.NotNil(t, out.GetTenant().GetPaymentMethodPresent())
	require.True(t, out.GetTenant().GetPaymentMethodPresent())
	raw, err := proto.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "pm_grpc_001")

	// The subscription attach/swap fired against the plan cell from the
	// record (read back verbatim — never client-supplied, never re-selected).
	require.Len(t, fx.sub.swaps, 1)
	require.Equal(t, "Pro", fx.sub.swaps[0].PlanKey)
	require.Equal(t, "pm_grpc_001", fx.sub.swaps[0].PaymentMethodRef)
	// TKT-316g (2026-11-21): every payment path derives the canonical
	// Customer from the anchored subscription. ZERO get-or-create calls;
	// one status read per RPC (SetupIntent + save); the explicit PM attach
	// targets the subscription's Customer, not a re-searched one.
	require.Empty(t, fx.pay.getOrCreateCalls)
	require.Len(t, fx.sub.statusCalls, 2)
	require.Len(t, fx.pay.saves, 1)
	require.Equal(t, "cus_grpc_sub_4242", fx.pay.saves[0].CustomerRef)
}

// ADR-027b D15/D16 + Deferred row 7 (successor ruling 2026-11-21): the
// dedicated PRE-confirm RPC reads only the OPAQUE token ref from the wire
// and forwards it to the founder-minted Customer update — no name/email
// on our wire, nothing logged or echoed by this handler.
func TestUpdateCustomerDetailsRPCForwardsOpaqueTokenRef(t *testing.T) {
	fx := newPaymentAssertionFx(t)
	tid := fx.createTenant(t, "ggwp-details")
	fx.grantRole(t, "ggwp-details", authz.Role("b2.org_admin"))
	fx.setPlan(t, "ggwp-details", "Pro")
	fx.setSubscription(t, "ggwp-details", "sub_grpc_details")
	ctx := assertionCtx(mintTenantAssertion(t, tid, "ggwp-details", "admin@pay.example", "b2.org_admin"))

	res, err := fx.srv.UpdateCustomerDetails(ctx, &tenantv1.UpdateCustomerDetailsRequest{
		Slug: "ggwp-details", ConfirmationTokenId: "ctoken_grpc_live",
		IdempotencyKey: stringPtr("grpc-details-key"),
	})
	require.NoError(t, err)
	require.True(t, res.GetUpdated())

	require.Len(t, fx.pay.updateCustomerCalls, 1)
	call := fx.pay.updateCustomerCalls[0]
	require.Equal(t, "cus_grpc_sub_4242", call.CustomerRef)
	require.Empty(t, fx.pay.getOrCreateCalls)
	require.Len(t, fx.sub.statusCalls, 1)
	require.Equal(t, "ctoken_grpc_live", call.ConfirmationTokenRef)
	require.Equal(t, "grpc-details-key:customer_details", call.IdempotencyKey)
	// The ack never echoes the token ref (nor any billing PII).
	raw, err := proto.Marshal(res)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "ctoken_grpc_live")
}

func TestPaymentRPCsOutOfWindowDenied(t *testing.T) {
	fx := newPaymentAssertionFx(t)
	tid := fx.createTenant(t, "ggwp-active")
	fx.grantRole(t, "ggwp-active", authz.Role("b2.org_admin"))
	fx.setStatus(t, "ggwp-active", journey.StatusActive)

	ctx := assertionCtx(mintTenantAssertion(t, tid, "ggwp-active", "admin@pay.example", "b2.org_admin"))

	_, err := fx.srv.CreatePaymentSetupIntent(ctx, &tenantv1.CreatePaymentSetupIntentRequest{Slug: "ggwp-active", IdempotencyKey: stringPtr("grpc-key-2")})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	_, err = fx.srv.SavePaymentMethod(ctx, &tenantv1.SavePaymentMethodRequest{Slug: "ggwp-active", PaymentMethodId: "pm_grpc_002", IdempotencyKey: stringPtr("grpc-key-2")})
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	require.Empty(t, fx.pay.getOrCreateCalls)
	require.Empty(t, fx.sub.creates)
}

func TestPaymentRPCsMemberRoleDenied(t *testing.T) {
	fx := newPaymentAssertionFx(t)
	tid := fx.createTenant(t, "ggwp-member")
	fx.grantRole(t, "ggwp-member", authz.Role("b2.org_member"))

	ctx := assertionCtx(mintTenantAssertion(t, tid, "ggwp-member", "admin@pay.example", "b2.org_member"))

	_, err := fx.srv.CreatePaymentSetupIntent(ctx, &tenantv1.CreatePaymentSetupIntentRequest{Slug: "ggwp-member", IdempotencyKey: stringPtr("grpc-key-3")})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	_, err = fx.srv.SavePaymentMethod(ctx, &tenantv1.SavePaymentMethodRequest{Slug: "ggwp-member", PaymentMethodId: "pm_grpc_003", IdempotencyKey: stringPtr("grpc-key-3")})
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	require.Empty(t, fx.pay.getOrCreateCalls)
}

func TestPaymentRPCsAssertionForOtherTenantDenied(t *testing.T) {
	fx := newPaymentAssertionFx(t)
	fx.createTenant(t, "ggwp-one")
	otherID := fx.createTenant(t, "ggwp-two")
	fx.grantRole(t, "ggwp-two", authz.Role("b2.org_admin"))

	// Assertion names tenant two; the addressed path is tenant one.
	ctx := assertionCtx(mintTenantAssertion(t, otherID, "ggwp-two", "admin@pay.example", "b2.org_admin"))

	_, err := fx.srv.CreatePaymentSetupIntent(ctx, &tenantv1.CreatePaymentSetupIntentRequest{Slug: "ggwp-one", IdempotencyKey: stringPtr("grpc-key-4")})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)

	_, err = fx.srv.SavePaymentMethod(ctx, &tenantv1.SavePaymentMethodRequest{Slug: "ggwp-one", PaymentMethodId: "pm_grpc_004", IdempotencyKey: stringPtr("grpc-key-4")})
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
}

func TestPaymentRPCsBackendAbsentUnavailable(t *testing.T) {
	fx := newPaymentAssertionFx(t)
	// Detach the stub seams — the honest backend-absent state.
	fx.svc.Payment = nil
	fx.svc.Subscriptions = nil
	tid := fx.createTenant(t, "ggwp-absent")
	fx.grantRole(t, "ggwp-absent", authz.Role("b2.org_admin"))

	ctx := assertionCtx(mintTenantAssertion(t, tid, "ggwp-absent", "admin@pay.example", "b2.org_admin"))

	_, err := fx.srv.CreatePaymentSetupIntent(ctx, &tenantv1.CreatePaymentSetupIntentRequest{Slug: "ggwp-absent", IdempotencyKey: stringPtr("grpc-key-5")})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unavailable, code)

	_, err = fx.srv.SavePaymentMethod(ctx, &tenantv1.SavePaymentMethodRequest{Slug: "ggwp-absent", PaymentMethodId: "pm_grpc_005", IdempotencyKey: stringPtr("grpc-key-5")})
	code, _ = journeyCode(t, err)
	require.Equal(t, codes.Unavailable, code)
}

func TestPaymentGRPCDetailProjectionWritesPresenceOnly(t *testing.T) {
	fx := newPaymentAssertionFx(t)
	tid := fx.createTenant(t, "ggwp-projection")
	fx.grantRole(t, "ggwp-projection", authz.Role("b2.org_admin"))
	fx.setPlan(t, "ggwp-projection", "Pro")
	fx.setSubscription(t, "ggwp-projection", "sub_grpc_existing")

	ctx := assertionCtx(mintTenantAssertion(t, tid, "ggwp-projection", "admin@pay.example", "b2.org_admin"))

	// Before any save: absent (false, explicit presence).
	out, err := fx.srv.GetTenant(ctx, &tenantv1.GetTenantRequest{Slug: "ggwp-projection"})
	require.NoError(t, err)
	require.NotNil(t, out.GetTenant().GetPaymentMethodPresent())
	require.False(t, out.GetTenant().GetPaymentMethodPresent())
	raw, err := proto.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "payment_method_id")

	// After the save: present; the raw id still nowhere on the wire.
	_, err = fx.srv.SavePaymentMethod(ctx, &tenantv1.SavePaymentMethodRequest{Slug: "ggwp-projection", PaymentMethodId: "pm_grpc_006_projection", IdempotencyKey: stringPtr("grpc-key-6")})
	require.NoError(t, err)
	out, err = fx.srv.GetTenant(ctx, &tenantv1.GetTenantRequest{Slug: "ggwp-projection"})
	require.NoError(t, err)
	require.True(t, out.GetTenant().GetPaymentMethodPresent())
	raw, err = proto.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "pm_grpc_006_projection")

	// Presence of the field on the wire is carried as an explicit
	// proto3 optional bool (Go pointer), asserted above.
}

func stringPtr(s string) *string { return &s }
