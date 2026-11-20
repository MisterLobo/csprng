// Sibling port: the unpaid first-invoice surface of the SaaS-lane
// structural shell (ADR-027b D9/D10). This is a NEW named port — no
// invoice port existed at the ADR's HEAD — widened into the port family
// under the ADR-027b acceptance (the ADR-047 D8 "new surface only at a
// consuming lane's dispatch + user ruling" gate is satisfied by that
// acceptance). It is a thin struct over the shared per-account hop
// (ADR-047 D9), with its own per-instance policy and no webhook
// material; the Stripe SDK stays in this package.
//
// The first Invoice is a STRUCTURAL artefact: created open/unpaid with
// no payment method, never finalized and never collected — no charge,
// no entitlement. Its provider state maps through a closed vocabulary
// and an unexpected (paid/void/uncollectible) state is a deterministic
// refusal, never a fabricated shell.
package payments

import (
	"context"
	"errors"
	"strings"

	stripe "github.com/stripe/stripe-go/v87"
)

// InvoiceUnpaid is the only mapped state this port returns: the first
// Invoice of the structural shell is unpaid/open. It is closed — no
// other value is legal on this surface.
const InvoiceUnpaid = "unpaid"

// InvoiceCollectionMethodForShell is the only legal collection method on
// the structural shell invoice. `send_invoice` is Stripe's out-of-band
// collection mode: no default payment method is required and no charge
// is attempted (the `charge_automatically` default 400s with a PM-less
// email-less Customer — resource_missing / collect-payment). This does
// NOT change the Subscription's own collection method, so the shell
// subscription stays `incomplete` per ADR-027b D10.
const InvoiceCollectionMethodForShell = stripe.InvoiceCollectionMethodSendInvoice

// InvoicePort is the closed unpaid-invoice surface. No caller may treat
// an unknown provider response as an accepted shell.
type InvoicePort interface {
	// CreateUnpaidInvoice creates the first Invoice for the shell
	// Customer/Subscription in an unpaid/open state, with NO payment
	// method and NO finalize/collection step. The caller key rides
	// request-level verbatim and is never logged or stored in metadata.
	CreateUnpaidInvoice(ctx context.Context, req CreateUnpaidInvoiceRequest) (CreateUnpaidInvoiceResult, error)
}

// CreateUnpaidInvoiceRequest carries the opaque shell refs and the
// caller-minted idempotency key. There is deliberately no payment
// method field — the invoice must stay unpaid (ADR-027b D1/D10).
type CreateUnpaidInvoiceRequest struct {
	CustomerRef     string
	SubscriptionRef string
	IdempotencyKey  string
}

// CreateUnpaidInvoiceResult carries the opaque invoice ref and the
// mapped closed status (always InvoiceUnpaid for a shell).
type CreateUnpaidInvoiceResult struct {
	InvoiceRef string
	Status     string
}

// StripeInvoicePort is the Stripe-backed InvoicePort — a thin struct
// over the account hop (ADR-047 D9), per-instance policy, no shared
// state with sibling ports, no webhook material.
type StripeInvoicePort struct {
	client     *stripe.Client
	policy     *stripeCallPolicy
	clock      Clock
	apiHeaders map[string][]string
	accountRef string
}

var _ InvoicePort = (*StripeInvoicePort)(nil)

// NewInvoicePort constructs the thin invoice port over a hop already
// built by NewAccount. It performs no second credential pass, carries
// no webhook secret at all, and builds its own per-instance resilience
// policy (never one account-wide policy instance).
func NewInvoicePort(acct *Account) (*StripeInvoicePort, error) {
	if acct == nil {
		return nil, errors.New("refusing to build: nil account handle")
	}
	policy, err := newStripeCallPolicy(acct.accountRef, acct.timeout, stripeAttemptClassify)
	if err != nil {
		return nil, err
	}
	apiHeaders := make(map[string][]string, len(acct.apiHeaders))
	for k, v := range acct.apiHeaders {
		apiHeaders[k] = append([]string(nil), v...)
	}
	return &StripeInvoicePort{
		client:     acct.client,
		policy:     policy,
		clock:      acct.clock,
		apiHeaders: apiHeaders,
		accountRef: acct.accountRef,
	}, nil
}

func (p *StripeInvoicePort) apiParams(idempotencyKey string) stripe.Params {
	// Mirror of the sibling ports' apiParams: pinned Stripe-Version
	// header; the caller-minted key rides request-level verbatim; this
	// port never mints, rewrites or drops keys.
	h := make(map[string][]string, len(p.apiHeaders))
	for k, v := range p.apiHeaders {
		h[k] = append([]string(nil), v...)
	}
	prm := stripe.Params{Headers: h}
	if key := strings.TrimSpace(idempotencyKey); key != "" {
		prm.IdempotencyKey = stripe.String(key)
	}
	return prm
}

// CreateUnpaidInvoice creates the first Invoice behind the adapter.
//
// Collection shape (the 2026-11-20 no-PM fix): `CollectionMethod=send_invoice`
// is set EXPLICITLY. Stripe defaults an invoice to `charge_automatically`,
// which makes it try to collect on a subscription invoice; with the
// email-less/PM-less shell Customer that attempt is a HTTP 400
// `resource_missing` ("This customer has no attached payment source or
// default payment method", doc anchor invoices/subscription#collect-payment).
// `send_invoice` makes the invoice out-of-band collected — no charge
// attempt, no PM — without changing the Subscription's own collection
// method (which stays charge_automatically so the shell stays `incomplete`,
// ADR-027b D10). `AutoAdvance=false` keeps the invoice in draft/unpaid and
// no finalize/pay call is made. No DefaultPaymentMethod is set. A provider
// state outside draft/open is refused deterministically (never a claimed
// shell that is really paid). Nothing here logs a ref or a key.
func (p *StripeInvoicePort) CreateUnpaidInvoice(ctx context.Context, req CreateUnpaidInvoiceRequest) (CreateUnpaidInvoiceResult, error) {
	if err := RejectPAN(req.CustomerRef, req.SubscriptionRef, req.IdempotencyKey); err != nil {
		return CreateUnpaidInvoiceResult{}, err
	}
	customer := strings.TrimSpace(req.CustomerRef)
	if customer == "" {
		return CreateUnpaidInvoiceResult{}, errors.New("payments: missing customer ref for shell invoice")
	}
	params := &stripe.InvoiceCreateParams{
		Customer:         stripe.String(customer),
		AutoAdvance:      stripe.Bool(false),
		CollectionMethod: stripe.String(string(InvoiceCollectionMethodForShell)),
	}
	if sub := strings.TrimSpace(req.SubscriptionRef); sub != "" {
		params.Subscription = stripe.String(sub)
	}
	params.Params = p.apiParams(req.IdempotencyKey)
	var inv *stripe.Invoice
	err := p.policy.do(ctx, "unpaid_invoice_create", func(callCtx context.Context) error {
		params.Context = callCtx
		var e error
		inv, e = p.client.V1Invoices.Create(callCtx, params)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return CreateUnpaidInvoiceResult{}, ErrCircuitOpen
		}
		return CreateUnpaidInvoiceResult{}, stripeCallError("create unpaid invoice", err)
	}
	switch inv.Status {
	case stripe.InvoiceStatusDraft, stripe.InvoiceStatusOpen:
		return CreateUnpaidInvoiceResult{InvoiceRef: inv.ID, Status: InvoiceUnpaid}, nil
	default:
		return CreateUnpaidInvoiceResult{}, errors.New("payments: invoice is not an unpaid shell")
	}
}
