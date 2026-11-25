// TKT-402 — consumer-only customer seam for marketplace checkout.
//
// This port is deliberately OUTSIDE CredentialingPort. The credentialing
// tenant seam stays byte-identical: its anchor is the canonical tenants.id
// and its metadata namespace belongs to the SaaS/FA lane. A consumer id is
// a different identity population and must never be written into that
// namespace. Here both values ride as separate metadata keys, so a lookup
// identifies one consumer inside one tenant rather than guessing between
// two bare UUIDs in a single unlabeled namespace.
//
// Placement follows the sibling-port rule (ADR-047 D9): a thin struct over
// the per-account hop built by NewAccount — one custody pass per account,
// N thin ports. No new credential, account reference, environment variable
// or webhook material is introduced, and the existing per-instance
// resilience policy is reused unchanged.
package payments

import (
	"context"
	"errors"
	"strings"

	"github.com/csprng/core/internal/coreexit"

	stripe "github.com/stripe/stripe-go/v87"
)

// ConsumerCustomerPort is the closed customer surface for the consumer
// checkout lane. Both identifiers are server-derived at the RPC boundary;
// neither is accepted from the request. A deterministic refusal on an
// ambiguous lookup is never retried or guessed.
type ConsumerCustomerPort interface {
	EnsureConsumerCustomer(ctx context.Context, consumerID, tenantID, idempotencyKey string) (ConsumerCustomerResult, error)
}

// ConsumerCustomerResult carries the opaque customer ref only.
type ConsumerCustomerResult struct {
	CustomerRef string
}

// StripeConsumerCustomerPort is the Stripe-backed consumer customer port:
// a thin struct over the shared account hop with its own policy instance,
// so a consumer-lane outage never shares breaker state with another lane.
type StripeConsumerCustomerPort struct {
	client     *stripe.Client
	policy     *stripeCallPolicy
	clock      Clock
	apiHeaders map[string][]string
	accountRef string
}

var _ ConsumerCustomerPort = (*StripeConsumerCustomerPort)(nil)

// NewConsumerCustomerPort constructs the consumer port over a hop already
// built by NewAccount. It performs no second credential pass and carries no
// webhook secret of its own.
func NewConsumerCustomerPort(acct *Account) (*StripeConsumerCustomerPort, error) {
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
	return &StripeConsumerCustomerPort{
		client:     acct.client,
		policy:     policy,
		clock:      acct.clock,
		apiHeaders: apiHeaders,
		accountRef: acct.accountRef,
	}, nil
}

// apiParams mirrors the sibling port: the pinned Stripe-Version header and
// the caller-minted key at request level only — never in metadata, never
// logged, never rewritten.
func (p *StripeConsumerCustomerPort) apiParams(idempotencyKey string) stripe.Params {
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

// EnsureConsumerCustomer searches on both anchors and returns exactly one
// customer, creating one only on a confident zero-hit read. More than one
// hit is a deterministic refusal — the custody never guesses. Both ids
// pass the PAN guard and the search-query validator before any wire call;
// the caller key rides request-level on the create leg only.
func (p *StripeConsumerCustomerPort) EnsureConsumerCustomer(ctx context.Context, consumerID, tenantID, idempotencyKey string) (ConsumerCustomerResult, error) {
	if err := RejectPAN(consumerID, tenantID, idempotencyKey); err != nil {
		coreexit.LogCoreExit("payments.EnsureConsumerCustomer", coreexit.ReasonValidationFailed, coreexit.CauseInvalidRequest, coreexit.StatusError)
		return ConsumerCustomerResult{}, err
	}
	if err := stripeSearchQueryValue(consumerID); err != nil {
		return ConsumerCustomerResult{}, err
	}
	if err := stripeSearchQueryValue(tenantID); err != nil {
		return ConsumerCustomerResult{}, err
	}
	var found *stripe.Customer
	searchErr := p.policy.do(ctx, "customer_lookup", func(callCtx context.Context) error {
		params := &stripe.CustomerSearchParams{}
		params.Query = "metadata['consumer_id']:'" + consumerID + "' AND metadata['tenant_id']:'" + tenantID + "'"
		params.Single = true
		params.Limit = stripe.Int64(5)
		params.Context = callCtx
		list := p.client.V1Customers.Search(callCtx, params)
		if list.Err() != nil {
			return list.Err()
		}
		matches := list.Data()
		switch len(matches) {
		case 0:
			return nil // zero hit — the caller creates below
		case 1:
			found = matches[0]
			return nil
		default:
			return errors.New("payments: ambiguous customer found for consumer anchor")
		}
	})
	if searchErr != nil {
		if errors.Is(searchErr, ErrCircuitOpen) {
			return ConsumerCustomerResult{}, ErrCircuitOpen
		}
		return ConsumerCustomerResult{}, stripeCallError("get-or-create consumer customer lookup", searchErr)
	}
	if found != nil {
		return ConsumerCustomerResult{CustomerRef: found.ID}, nil
	}
	cparams := &stripe.CustomerCreateParams{
		Metadata: map[string]string{"consumer_id": consumerID, "tenant_id": tenantID},
	}
	cparams.Params = p.apiParams(idempotencyKey)
	var created *stripe.Customer
	err := p.policy.do(ctx, "customer_create", func(callCtx context.Context) error {
		cparams.Context = callCtx
		var e error
		created, e = p.client.V1Customers.Create(callCtx, cparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return ConsumerCustomerResult{}, ErrCircuitOpen
		}
		return ConsumerCustomerResult{}, stripeCallError("create consumer customer", err)
	}
	return ConsumerCustomerResult{CustomerRef: created.ID}, nil
}
