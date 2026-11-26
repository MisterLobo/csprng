package server

// TKT-402 — PRODUCTION tenant-payment-port resolver (no fake in this path).
//
// The tenant is MoR on the consumer charge (ADR-029). For every consumer
// RPC, this resolver reads the tenant's OWN wrapped restricted key from
// tenant_<slug>.market_wrapped_api_key via the shared marketkey lookup,
// unwraps it per call through the purpose-bound Transit RSA arm, receipts
// exactly one tenant_unwrap_op row BEFORE any Stripe port exists, builds one
// API-only account hop anchored to the tenant id, and returns the two thin
// ports over that single hop (ADR-047 D9). Plaintext is wiped immediately
// after the hop is built. No platform credential, platform account ref or
// Stripe-Account header is ever involved.
//
// Every atom is an injectable seam so the production shape is exercised by
// hermetic tests with a fake lookup/unwrapper/sink; the composition root
// supplies the real implementations. A failure at ANY atom returns no
// ports — never a partial pair, never a platform fallback.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/marketkey"
	"github.com/csprng/core/internal/mint"
	"github.com/csprng/core/internal/openbao"
	"github.com/csprng/core/internal/payments"
)

// tenantPaymentUnwrapTag is the closed audit callsite tag for this carrier.
const tenantPaymentUnwrapTag = "consumer-payment"

var errTenantPaymentCustodyRefused = errors.New("consumer payment: tenant custody refused")

// tenantMarketKeyName is the purpose-bound RSA sibling key inside the
// tenant's own Transit mount; never a platform key and never re-derived per
// call at the hot path.
func tenantMarketKeyName(slug string) string { return slug + "-market-pub" }

// The four seams below are the production composition atoms. Tests inject
// hermetic doubles; the constructor at the bottom binds the real ones.
type tenantWrappedKeyLookup func(ctx context.Context, binding mint.TenantBinding) ([]byte, uint32, error)
type tenantUnwrapperFactory func(slug string) (payments.MarketKeyUnwrapper, error)
type tenantAuditFactory func(binding mint.TenantBinding) (payments.MarketUnwrapAuditSink, error)
type tenantAccountFactory func(creds payments.Credentials) (*payments.Account, error)

type tenantStripePortResolver struct {
	lookup     tenantWrappedKeyLookup
	unwrapFor  tenantUnwrapperFactory
	auditFor   tenantAuditFactory
	newAccount tenantAccountFactory
}

var _ TenantPaymentPortResolver = (*tenantStripePortResolver)(nil)

// NewTenantPaymentPortResolver builds the production carrier from existing
// seams only: the process DSN, the OpenBao Transit client and the platform
// audit logger. No new env name, Vault path or secret material is introduced.
// Any missing atom refuses construction: the consumer service then keeps
// its honest fail-closed default rather than booting a half-wired carrier.
func NewTenantPaymentPortResolver(dsn string, transit *openbao.TransitClient, logger audit.AuditLogger) (TenantPaymentPortResolver, error) {
	if strings.TrimSpace(dsn) == "" || transit == nil || logger == nil {
		return nil, fmt.Errorf("%w: missing custody atom", errTenantPaymentCustodyRefused)
	}
	sink := audit.TenantUnwrapAuditSink{Logger: logger}
	return &tenantStripePortResolver{
		lookup: tenantWrappedKeyLookup(marketkey.NewLookup(dsn)),
		unwrapFor: func(slug string) (payments.MarketKeyUnwrapper, error) {
			return openbao.NewMarketTransitRSAUnwrapper(transit, slug, tenantMarketKeyName(slug))
		},
		auditFor: func(mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
			return sink, nil
		},
		newAccount: payments.NewAccount,
	}, nil
}

// ResolveTenantPaymentPorts is the one custody pass per consumer RPC. The
// tenant argument is the directory row already validated by the handler;
// neither the tenant id nor the mount/key source is ever client-presented.
func (r *tenantStripePortResolver) ResolveTenantPaymentPorts(ctx context.Context, tenant authz.TenantResolution) (tenantPaymentPorts, error) {
	if r == nil || r.lookup == nil || r.unwrapFor == nil || r.auditFor == nil || r.newAccount == nil {
		return tenantPaymentPorts{}, fmt.Errorf("%w: resolver not wired", errTenantPaymentCustodyRefused)
	}
	tid := strings.TrimSpace(tenant.ID.String())
	slug := strings.TrimSpace(tenant.Slug)
	if tenant.ID == uuid.Nil || slug == "" || tid != tenant.ID.String() {
		return tenantPaymentPorts{}, fmt.Errorf("%w: invalid tenant row", errTenantPaymentCustodyRefused)
	}
	binding := mint.TenantBinding{TenantID: tid, Slug: slug, SchemaName: "tenant_" + slug}

	wrapped, version, err := r.lookup(ctx, binding)
	if err != nil || len(wrapped) == 0 || version == 0 {
		return tenantPaymentPorts{}, fmt.Errorf("%w: wrapped key lookup", errTenantPaymentCustodyRefused)
	}
	// The full kid is the byte-exact AAD binding: the SAME string goes to
	// the unwrapper and into the single audit receipt. The RSA arm refuses
	// any kid outside the pinned grammar before it touches Transit.
	kid := fmt.Sprintf("tenant/%s/kek/market/v%d", tid, version)
	unwrapper, err := r.unwrapFor(slug)
	if err != nil || unwrapper == nil {
		return tenantPaymentPorts{}, fmt.Errorf("%w: unwrapper construction", errTenantPaymentCustodyRefused)
	}
	sink, err := r.auditFor(binding)
	if err != nil || sink == nil {
		return tenantPaymentPorts{}, fmt.Errorf("%w: audit sink", errTenantPaymentCustodyRefused)
	}

	plaintext, unwrapErr := unwrapper.UnwrapMarketKey(ctx, kid, wrapped)
	verdict := audit.TenantUnwrapVerdictUnwrapped
	if unwrapErr != nil {
		verdict = audit.TenantUnwrapVerdictUnwrapRefused
	}
	// Exactly one receipt per unwrap attempt, BEFORE the hop is built. A
	// receipt that cannot be written refuses the attempt outright.
	receiptErr := sink.WriteMarketUnwrap(ctx, payments.MarketUnwrapAuditRow{
		TenantID:      tid,
		Tag:           tenantPaymentUnwrapTag,
		KID:           kid,
		PolicyVersion: audit.TenantUnwrapPolicyVersion,
		Verdict:       verdict,
		Scope:         audit.TenantUnwrapMarketScope,
	})
	if receiptErr != nil {
		wipeTenantKey(plaintext)
		return tenantPaymentPorts{}, fmt.Errorf("%w: unwrap receipt", errTenantPaymentCustodyRefused)
	}
	if unwrapErr != nil || len(plaintext) == 0 {
		wipeTenantKey(plaintext)
		return tenantPaymentPorts{}, fmt.Errorf("%w: unwrap refused", errTenantPaymentCustodyRefused)
	}

	// One API-only hop per call, anchored to the tenant id. The plaintext
	// string handed to NewAccount is the only copy the Stripe client holds;
	// the source bytes are wiped as soon as the hop returns.
	acct, err := r.newAccount(payments.Credentials{
		APIKey:     string(plaintext),
		APIOnly:    true,
		AccountRef: "tenant/" + tid,
	})
	wipeTenantKey(plaintext)
	if err != nil || acct == nil {
		return tenantPaymentPorts{}, fmt.Errorf("%w: account hop", errTenantPaymentCustodyRefused)
	}
	customers, err := payments.NewConsumerCustomerPort(acct)
	if err != nil {
		return tenantPaymentPorts{}, fmt.Errorf("%w: customer port", errTenantPaymentCustodyRefused)
	}
	payment, err := payments.NewCredentialingPort(acct)
	if err != nil {
		return tenantPaymentPorts{}, fmt.Errorf("%w: credentialing port", errTenantPaymentCustodyRefused)
	}
	return tenantPaymentPorts{Payment: payment, Customers: customers}, nil
}

func wipeTenantKey(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
