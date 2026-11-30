package server

// TKT-402 — hermetic proof of the PRODUCTION tenant-payment resolver. The
// resolver code path is the real one; only its four composition atoms are
// injected doubles. It builds a real payments.Account hop, real thin ports,
// and a real audit.TenantUnwrapAuditSink. No DSN, network, Transit or Stripe
// credential is used. No t.Run.

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/mint"
	"github.com/csprng/core/internal/payments"
)

const (
	tenantResolverTestSlug = "acme-tenant"
	tenantResolverTestKey  = "sk_test_tenantWrappedRestrictedKey042"
)

func tenantResolverTestRow() authz.TenantResolution {
	return authz.TenantResolution{
		ID:         uuid.MustParse(testTenantUUID),
		Slug:       tenantResolverTestSlug,
		SchemaName: "tenant_" + tenantResolverTestSlug,
	}
}

type recordingWrappedKeyLookup struct {
	binding mint.TenantBinding
	ct      []byte
	version uint32
	err     error
	calls   int
}

func (l *recordingWrappedKeyLookup) lookup(_ context.Context, binding mint.TenantBinding) ([]byte, uint32, error) {
	l.calls++
	l.binding = binding
	if l.err != nil {
		return nil, 0, l.err
	}
	return append([]byte(nil), l.ct...), l.version, nil
}

type recordingTenantUnwrapper struct {
	slug      string
	kid       string
	wrapped   []byte
	plaintext []byte
	err       error
	calls     int
}

func (u *recordingTenantUnwrapper) UnwrapMarketKey(_ context.Context, kid string, wrapped []byte) ([]byte, error) {
	u.calls++
	u.kid = kid
	u.wrapped = append([]byte(nil), wrapped...)
	if u.err != nil {
		return nil, u.err
	}
	u.plaintext = []byte(tenantResolverTestKey)
	return u.plaintext, nil
}

type recordingAuditLogger struct {
	actions      []string
	resourceIDs  []string
	verifyCalled bool
}

func (l *recordingAuditLogger) Log(_ context.Context, action string, _ audit.Actor, resource audit.Resource, _ ...audit.Option) error {
	l.actions = append(l.actions, action)
	l.resourceIDs = append(l.resourceIDs, resource.ID)
	return nil
}

func (l *recordingAuditLogger) Verify(context.Context, uuid.UUID) (bool, error) {
	l.verifyCalled = true
	return true, nil
}

type recordingAccountFactory struct {
	creds payments.Credentials
	calls int
}

func (f *recordingAccountFactory) newAccount(creds payments.Credentials) (*payments.Account, error) {
	f.calls++
	f.creds = creds
	return payments.NewAccount(creds)
}

type failingAuditSink struct{}

func (failingAuditSink) WriteMarketUnwrap(context.Context, payments.MarketUnwrapAuditRow) error {
	return errors.New("receipt refused")
}

func TestProductionTenantResolverBuildsTenantAnchoredPorts(t *testing.T) {
	lookup := &recordingWrappedKeyLookup{
		ct:      []byte("vault:v1:dGVuYW50LXdyYXBwZWQtY2VsbA=="),
		version: 3,
	}
	unwrapper := &recordingTenantUnwrapper{}
	logger := &recordingAuditLogger{}
	accounts := &recordingAccountFactory{}
	r := &tenantStripePortResolver{
		lookup: lookup.lookup,
		unwrapFor: func(slug string) (payments.MarketKeyUnwrapper, error) {
			unwrapper.slug = slug
			return unwrapper, nil
		},
		auditFor: func(mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
			return audit.TenantUnwrapAuditSink{Logger: logger}, nil
		},
		newAccount: accounts.newAccount,
	}

	row := tenantResolverTestRow()
	ports, err := r.ResolveTenantPaymentPorts(context.Background(), row)
	require.NoError(t, err)
	require.NotNil(t, ports.Payment)
	require.NotNil(t, ports.Customers)
	require.IsType(t, (*payments.StripeCredentialingPort)(nil), ports.Payment)
	require.IsType(t, (*payments.StripeConsumerCustomerPort)(nil), ports.Customers)

	// The tenant row's OWN id/slug drive the lookup and the Transit mount.
	require.Equal(t, 1, lookup.calls)
	require.Equal(t, row.ID.String(), lookup.binding.TenantID)
	require.Equal(t, tenantResolverTestSlug, lookup.binding.Slug)
	require.Equal(t, "tenant_"+tenantResolverTestSlug, lookup.binding.SchemaName)
	require.Equal(t, tenantResolverTestSlug, unwrapper.slug)
	require.Equal(t, tenantResolverTestSlug+"-market-pub", tenantMarketKeyName(unwrapper.slug))

	// Byte-exact kid binding: one string to the unwrapper AND the receipt.
	wantKID := fmt.Sprintf("tenant/%s/kek/market/v3", row.ID.String())
	require.Equal(t, wantKID, unwrapper.kid)
	require.Equal(t, []byte("vault:v1:dGVuYW50LXdyYXBwZWQtY2VsbA=="), unwrapper.wrapped)
	require.Equal(t, []string{audit.ActionTenantUnwrapOp}, logger.actions)
	require.Equal(t, []string{wantKID}, logger.resourceIDs)
	require.False(t, logger.verifyCalled)

	// One API-only hop per call, anchored to the tenant — never
	// platform-saas, never a webhook secret fabricated at this site.
	require.Equal(t, 1, accounts.calls)
	require.Equal(t, "tenant/"+row.ID.String(), accounts.creds.AccountRef)
	require.True(t, accounts.creds.APIOnly)
	require.Empty(t, accounts.creds.WebhookSecret)
	require.Equal(t, tenantResolverTestKey, accounts.creds.APIKey)
	for _, b := range unwrapper.plaintext {
		require.Zero(t, b, "plain key bytes are wiped after the hop is built")
	}
}

func TestProductionTenantResolverRefusesBeforeWire(t *testing.T) {
	row := tenantResolverTestRow()

	// Lookup failure: no unwrap, no receipt, no account, no ports.
	lookup := &recordingWrappedKeyLookup{err: errors.New("lookup unavailable")}
	unwrapper := &recordingTenantUnwrapper{}
	logger := &recordingAuditLogger{}
	accounts := &recordingAccountFactory{}
	r := &tenantStripePortResolver{
		lookup:    lookup.lookup,
		unwrapFor: func(string) (payments.MarketKeyUnwrapper, error) { return unwrapper, nil },
		auditFor: func(mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
			return audit.TenantUnwrapAuditSink{Logger: logger}, nil
		},
		newAccount: accounts.newAccount,
	}
	ports, err := r.ResolveTenantPaymentPorts(context.Background(), row)
	require.Error(t, err)
	require.Nil(t, ports.Payment)
	require.Nil(t, ports.Customers)
	require.Zero(t, unwrapper.calls)
	require.Empty(t, logger.actions)
	require.Zero(t, accounts.calls)

	// Unwrap refusal still receipts exactly ONE unwrap-refused row and
	// builds no account. The audit sink itself is the real one.
	lookup = &recordingWrappedKeyLookup{ct: []byte("vault:v1:Y3Q="), version: 1}
	unwrapper = &recordingTenantUnwrapper{err: errors.New("transit refused")}
	logger = &recordingAuditLogger{}
	accounts = &recordingAccountFactory{}
	r = &tenantStripePortResolver{
		lookup:    lookup.lookup,
		unwrapFor: func(string) (payments.MarketKeyUnwrapper, error) { return unwrapper, nil },
		auditFor: func(mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
			return audit.TenantUnwrapAuditSink{Logger: logger}, nil
		},
		newAccount: accounts.newAccount,
	}
	ports, err = r.ResolveTenantPaymentPorts(context.Background(), row)
	require.Error(t, err)
	require.Nil(t, ports.Payment)
	require.Nil(t, ports.Customers)
	require.Equal(t, []string{audit.ActionTenantUnwrapOp}, logger.actions)
	require.Zero(t, accounts.calls)

	// A receipt that cannot be written refuses before the hop: no ports.
	lookup = &recordingWrappedKeyLookup{ct: []byte("vault:v1:Y3Q="), version: 1}
	unwrapper = &recordingTenantUnwrapper{}
	accounts = &recordingAccountFactory{}
	r = &tenantStripePortResolver{
		lookup:    lookup.lookup,
		unwrapFor: func(string) (payments.MarketKeyUnwrapper, error) { return unwrapper, nil },
		auditFor: func(mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
			return failingAuditSink{}, nil
		},
		newAccount: accounts.newAccount,
	}
	ports, err = r.ResolveTenantPaymentPorts(context.Background(), row)
	require.Error(t, err)
	require.Nil(t, ports.Payment)
	require.Nil(t, ports.Customers)
	require.Zero(t, accounts.calls)
}

func TestTenantPaymentResolverProductionConstructorRefusesMissingAtoms(t *testing.T) {
	resolver, err := NewTenantPaymentPortResolver("", nil, nil)
	require.Error(t, err)
	require.Nil(t, resolver)

	// A malformed tenant row never reaches the wrapped-key lookup.
	r := &tenantStripePortResolver{
		lookup:     func(context.Context, mint.TenantBinding) ([]byte, uint32, error) { return nil, 0, nil },
		unwrapFor:  func(string) (payments.MarketKeyUnwrapper, error) { return nil, nil },
		auditFor:   func(mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) { return nil, nil },
		newAccount: payments.NewAccount,
	}
	ports, err := r.ResolveTenantPaymentPorts(context.Background(), authz.TenantResolution{})
	require.Error(t, err)
	require.Nil(t, ports.Payment)
	require.Nil(t, ports.Customers)
}
