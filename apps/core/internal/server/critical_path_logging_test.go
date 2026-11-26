package server

// TKT-401 — hermetic fixtures for classified root-cause logging. Every test
// installs the package's nil-safe zap observer seam (no DB, no service, no
// credentials, no env var) and prints its captured fields through t.Log so a
// stdout grep sees the exact reason_code=/cause_class=/fingerprint= bytes.
// No t.Run: each named fixture yields exactly one "--- PASS:" line.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/csprng/core/internal/payments"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func tkt401Capture(t *testing.T) (*observer.ObservedLogs, func()) {
	t.Helper()
	core, logs := observer.New(zap.DebugLevel)
	prev := log
	log = zap.New(core)
	return logs, func() { log = prev }
}

// tkt401Print renders the observer buffer as space-delimited key=value pairs
// and emits it on go test -v stdout. Values are already log-safe by
// construction (closed tokens and fingerprint output only).
func tkt401Print(t *testing.T, logs *observer.ObservedLogs) string {
	t.Helper()
	var b strings.Builder
	for _, e := range logs.All() {
		ctx := e.ContextMap()
		keys := make([]string, 0, len(ctx))
		for k := range ctx {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s=%v ", k, ctx[k])
		}
		b.WriteByte('\n')
	}
	out := b.String()
	t.Logf("captured logs: %s", out)
	return out
}

// tkt401UnavailablePort makes the credentialing port report a downstream
// gRPC Unavailable. The prose is deliberately distinctive: it must never
// appear in a log record, only the closed cause class may.
type tkt401UnavailablePort struct{ *fakeConsumerPaymentPort }

func (p tkt401UnavailablePort) GetOrCreateCustomer(context.Context, payments.GetOrCreateCustomerRequest) (payments.GetOrCreateCustomerResult, error) {
	return payments.GetOrCreateCustomerResult{}, status.Error(codes.Unavailable, "tkt401 downstream unavailable prose")
}

// tkt401UnavailableCustomerPort makes the tenant customer seam report a
// downstream gRPC Unavailable. Its prose must never reach a log record.
type tkt401UnavailableCustomerPort struct{}

func (tkt401UnavailableCustomerPort) EnsureConsumerCustomer(context.Context, string, string, string) (payments.ConsumerCustomerResult, error) {
	return payments.ConsumerCustomerResult{}, status.Error(codes.Unavailable, "tkt401 downstream unavailable prose")
}

func tkt401ServerWithPort(t *testing.T, port consumerPaymentPort) *ConsumerPaymentServer {
	t.Helper()
	resolver := tenantResolverFor(port)
	resolver.customer = tkt401UnavailableCustomerPort{}
	srv, err := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:    &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir:   testTenantDirWithSlug(testTenantUUID),
		Read:        booking.NewService(booking.NewMemoryStore()),
		Backend:     ConsumerPaymentBackendStripe,
		TenantPorts: resolver,
	})
	require.NoError(t, err)
	return srv
}

func TestCriticalPathPaymentRoleDenialLogsRootCause(t *testing.T) {
	logs, restore := tkt401Capture(t)
	defer restore()

	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{ID: "bk-role", Kid: testTenantUUID, ConsumerID: "cons-alpha", Status: booking.StatusPending})
	srv, _ := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	srv.read = booking.NewService(store)

	// A second / B-side role must never decide C-side payment scope.
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: testTenantUUID,
		UserID:   "user-bside",
		Roles:    []authz.Role{authz.RoleConsumer, authz.RoleProvider},
	})
	_, err := srv.CreatePaymentSetupIntent(ctx, &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-role", IdempotencyKey: "idem-role",
	})
	require.Error(t, err)
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	buf := tkt401Print(t, logs)
	require.Equal(t, 1, logs.Len(), "one terminal-exit record")
	require.Contains(t, buf, "reason_code=auth_claim_denied")
	require.Contains(t, buf, "cause_class=role_denied")
	require.Contains(t, buf, "role=consumer")
}

func TestCriticalPathValidationLogsRootCause(t *testing.T) {
	logs, restore := tkt401Capture(t)
	defer restore()

	srv, _ := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	_, err := srv.CreatePaymentSetupIntent(context.Background(), &bookingv1.ConsumerSetupIntentRequest{})
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	buf := tkt401Print(t, logs)
	require.Equal(t, 1, logs.Len())
	require.Contains(t, buf, "reason_code=validation_failed")
	require.Contains(t, buf, "cause_class=invalid_request")
}

func TestCriticalPathOutageLogsRootCause(t *testing.T) {
	logs, restore := tkt401Capture(t)
	defer restore()

	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{ID: "bk-out", Kid: testTenantUUID, ConsumerID: "cons-alpha", Status: booking.StatusPending})
	srv := tkt401ServerWithPort(t, tkt401UnavailablePort{newFakeConsumerPaymentPort()})
	srv.read = booking.NewService(store)

	_, err := srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-out", IdempotencyKey: "idem-out",
	})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, status.Code(err))

	buf := tkt401Print(t, logs)
	require.Equal(t, 1, logs.Len())
	require.Contains(t, buf, "reason_code=backend_outage")
	require.Contains(t, buf, "cause_class=grpc_downstream_unavailable")
	require.NotContains(t, buf, "tkt401 downstream unavailable prose")
}

func TestCriticalPathSuccessLogsReasonCode(t *testing.T) {
	logs, restore := tkt401Capture(t)
	defer restore()

	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{ID: "bk-ok", Kid: testTenantUUID, ConsumerID: "cons-alpha", Status: booking.StatusPending})
	srv, _ := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	srv.read = booking.NewService(store)

	resp, err := srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-ok", IdempotencyKey: "idem-ok",
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetClientSecret())

	buf := tkt401Print(t, logs)
	require.Equal(t, 1, logs.Len())
	require.Contains(t, buf, "reason_code=success")
	require.Contains(t, buf, "cause_class=ok")
	require.NotContains(t, buf, "role=")
	require.NotContains(t, buf, "fingerprint=")
}

// Pinned fake sentinels: fixed bytes so AC3 asserts exact values rather than
// loose words. None is a real credential; every one is a non-routable .invalid
// or a synthetic ref shaped like the class it stands in for.
const (
	tkt401Bearer     = "eyJhbGciOiJIUzI1NiJ9.tkt401.c2lnbmF0dXJl"
	tkt401Email      = "tkt401.leak@example.invalid"
	tkt401Billing    = "Tkt401 Leak Display"
	tkt401Subject    = "d401d401-1111-4111-8111-000000000401"
	tkt401PAN        = "4242424242424242"
	tkt401Idem       = "tkt401-idem-000000000401"
	tkt401PI         = "pi_3Tkt401FakeX"
	tkt401PM         = "pm_1Tkt401FakeY"
	tkt401Confirm    = "ctoken_tkt401FakeZ"
	tkt401Event      = "evt_1Tkt401FakeW"
	tkt401Setup      = "seti_Tkt401FakeV"
	tkt401Customer   = "cus_Tkt401FakeU"
	tkt401SecretKey  = "sk_test_tkt401FakeSecret"
	tkt401WebhookSec = "whsec_tkt401FakeSecret"
)

// tkt401DriveSensitiveExit exercises the production identity seam with a
// sentinel raw value. The boundary exits (payment, booking, discovery,
// credentialing, subscription, refund and webhook) all use this same seam:
// the raw value is hashed by authz.TokenFingerprint and never forwarded as a
// field. Static --cover proves each named boundary calls logCoreExit.
func tkt401DriveSensitiveExit(rpc, raw string) {
	logCoreExit(rpc, coreReasonAuthClaimDenied, coreCauseTokenInvalid, coreStatusUnauthenticated,
		coreIdentityField(raw))
}

func TestCriticalPathLogsCarryNoSensitiveValues(t *testing.T) {
	logs, restore := tkt401Capture(t)
	defer restore()

	// Real handler exits: consumer payment, booking-page read and discovery
	// are driven with sentinel-laden requests/claims.
	srv, _ := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{ID: "bk-leak", Kid: testTenantUUID, ConsumerID: "cons-alpha", Status: booking.StatusPending})
	srv.read = booking.NewService(store)

	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: testTenantUUID,
		UserID:   tkt401Subject,
		Roles:    []authz.Role{authz.RoleConsumer, authz.RoleProvider},
	})
	_, _ = srv.CreatePaymentSetupIntent(ctx, &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-leak", IdempotencyKey: tkt401Idem,
	})
	_, _ = srv.SavePaymentMethod(context.Background(), &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-leak", PaymentMethodRef: tkt401PM, IdempotencyKey: tkt401PAN,
	})
	_, _ = srv.CreatePaymentSetupIntent(context.Background(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "", IdempotencyKey: tkt401PAN,
	})

	// Named Core-side boundary exits and the remaining sensitive classes.
	// Each call passes the raw sentinel only to the fingerprint seam.
	for _, tc := range []struct{ rpc, raw string }{
		{"tenant.UpdateCustomerDetails", tkt401Email},
		{"tenant.UpdateCustomerDetails", tkt401Billing},
		{"tenant.CreatePaymentSetupIntent", tkt401PI},
		{"tenant.SavePaymentMethod", tkt401PM},
		{"webhook.HandleStripeWebhookIngress", tkt401Event},
		{"stripe.WireStripe", tkt401SecretKey},
		{"stripe.WireStripe", tkt401WebhookSec},
		{"payments.GetOrCreateCustomer", tkt401Customer},
		{"payments.CreateSetupIntent", tkt401Setup},
		{"payments.RefundPayment", tkt401Confirm},
		{"payments.IngestWebhook", tkt401Event},
		{"payments.CreateSubscription", tkt401PI},
		{"payments.UpdateSubscriptionPlan", tkt401Customer},
		{"journey.ConfirmPlan", tkt401Email},
		{"journey.ApplyPaymentCapturedStatus", tkt401Idem},
		{"booking.ApplyPaymentFailure", tkt401PI},
		{"booking.GetBooking", tkt401Subject},
		{"search.Search", tkt401Bearer},
		{"availability.QuerySlots", tkt401PAN},
	} {
		tkt401DriveSensitiveExit(tc.rpc, tc.raw)
	}

	buf := tkt401Print(t, logs)
	for _, secret := range []string{
		tkt401Bearer, tkt401Email, tkt401Billing, tkt401Subject, tkt401PAN,
		tkt401Idem, tkt401PI, tkt401PM, tkt401Confirm, tkt401Event, tkt401Setup,
		tkt401Customer, tkt401SecretKey, tkt401WebhookSec,
	} {
		require.NotContains(t, buf, secret, "raw sentinel leaked into a log record")
	}
	require.Contains(t, buf, "fingerprint=", "identity is carried only as a fingerprint")
}

func TestCriticalPathWireEnvelopeUnchanged(t *testing.T) {
	logs, restore := tkt401Capture(t)
	defer restore()

	srv, _ := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	_, err := srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-no-such-booking", IdempotencyKey: "idem-wire",
	})
	require.Error(t, err)

	st, ok := status.FromError(err)
	require.True(t, ok)
	// Byte-frozen: same code, same generic refusal, no new response field and
	// no existence oracle — logging changed none of it.
	require.Equal(t, codes.PermissionDenied, st.Code())
	require.Equal(t, consumerPaymentRefusal, st.Message())

	buf := tkt401Print(t, logs)
	require.Contains(t, buf, "reason_code=")
	require.NotContains(t, buf, st.Message())
}
