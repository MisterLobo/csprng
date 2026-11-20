// Sibling port: the ordinary SaaS subscription surface (ADR-047 D4,
// closed vocabulary `active|past_due|canceled|unpaid|incomplete`; cut
// at the TKT-316g dispatch under the D-Ext-Sub re-match, N6).
//
// The subscription port is the money path for the SaaS lane: ADR-012a
// D6 (the single granting path) consumes it only at the attach/swap
// seam. It carries no PAN path at all by construction — off-session
// charges against a saved payment method — and the same no-PAN
// assertions are carried defensively anyway (RejectPAN at every
// entry, mirroring the family).
//
// Placement (ADR-047 D9): thin struct over the shared per-account
// hop (NewAccount) — one custody pass per account, N thin ports.
// This port owns no webhook path and carries no webhook material at
// all (ADR-047 D6(a)): no IngestWebhook entry exists here, and no
// webhook secret is read, stored, or required anywhere in this file.
// Construction goes through the hop at the composition root; this
// package never unwraps credentials (the unwrap stays at the wiring
// seam — TKT-316j/k).
//
// Closed vocabulary (pinned, ADR-047 D4): every provider value maps
// or errors deterministically; unknown ⇒ deterministic error, never a
// fabricated port vocabulary.
package payments

import (
	"context"
	"errors"
	"fmt"
	"strings"

	stripe "github.com/stripe/stripe-go/v87"
)

// Closed subscription vocabulary (ADR-047 D4). No other value is legal.
const (
	SubscriptionActive     = "active"
	SubscriptionPastDue    = "past_due"
	SubscriptionCanceled   = "canceled"
	SubscriptionUnpaid     = "unpaid"
	SubscriptionIncomplete = "incomplete"
)

// ErrPlanPriceUnresolved is returned when no sellable Price resolves
// for the requested plan cell — the metadata_absent-adjacent class at
// this seam (ADR-012a D8): never a guess, never a fabricated price.
var ErrPlanPriceUnresolved = errors.New("payments: plan price unresolved (metadata absent)")

// ErrPlanPriceAmbiguous is returned when more than one sellable Price
// resolves for the plan cell — the custody never guesses a winner.
var ErrPlanPriceAmbiguous = errors.New("payments: ambiguous plan price resolution (refusing to guess)")

// ErrPlanPriceMetadataMismatch is returned when the resolved sellable
// Price does not carry the requested plan_key in metadata — the
// metadata_mismatch-adjacent class.
var ErrPlanPriceMetadataMismatch = errors.New("payments: plan price metadata mismatch")

// SubscriptionPort is the closed subscription surface. No other value
// is legal; no caller may treat an unknown port response as accepted.
type SubscriptionPort interface {
	// CreateSubscription attaches a NEW subscription to the customer
	// against the sellable Price for the requested plan cell. The
	// caller key rides request-level verbatim (Stripe Idempotency-Key
	// class); it never enters metadata, never logs, never persists.
	// When a Subscription already exists for this customer the caller
	// must use UpdateSubscriptionPlan instead (attach/swap, never a
	// second create).
	CreateSubscription(ctx context.Context, req CreateSubscriptionRequest) (CreateSubscriptionResult, error)
	// UpdateSubscriptionPlan swaps the plan on an existing Subscription
	// (attach/swap-not-create on re-entry). Swapping to the price the
	// subscription already carries is a deterministic no-op returning
	// the current status.
	UpdateSubscriptionPlan(ctx context.Context, req UpdateSubscriptionPlanRequest) (UpdateSubscriptionPlanResult, error)
	// CancelSubscription cancels the subscription. Re-entry callers
	// must not fabricate a success on an unknown ref.
	CancelSubscription(ctx context.Context, req CancelSubscriptionRequest) (CancelSubscriptionResult, error)
	// SubscriptionStatus reads the mapped provider state through the
	// closed vocabulary. Unknown provider states are a deterministic
	// error, never a fabricated port status.
	SubscriptionStatus(ctx context.Context, req SubscriptionStatusRequest) (SubscriptionStatusResult, error)
	// CreateUnactivatedSubscription creates the STRUCTURAL shell
	// Subscription (ADR-027b D9/D10): the sellable Price resolves through
	// the same seam, but there is NO default PaymentMethod and the
	// subscription is created in the closed `incomplete` state — no
	// charge, no entitlement. This is a distinct verb; CreateSubscription
	// (the charged path) is never loosened to express a shell.
	CreateUnactivatedSubscription(ctx context.Context, req CreateUnactivatedSubscriptionRequest) (CreateUnactivatedSubscriptionResult, error)
}

// CreateSubscriptionRequest carries the customer ref, the opaque plan
// cell, the PM ref (attached as default_payment_method) and the
// caller key. PlanKey is the tenant's `plan` cell verbatim — never a
// client-supplied option, never re-selected at this seam.
type CreateSubscriptionRequest struct {
	CustomerRef      string
	PlanKey          string
	PaymentMethodRef string
	IdempotencyKey   string
}

// CreateSubscriptionResult carries the opaque refs and the mapped
// status (closed vocabulary).
type CreateSubscriptionResult struct {
	SubscriptionRef string
	Status          string
}

// UpdateSubscriptionPlanRequest carries the subscription ref, the
// opaque plan cell, the PM ref (re-pinned as default_payment_method)
// and the caller key.
type UpdateSubscriptionPlanRequest struct {
	SubscriptionRef  string
	PlanKey          string
	PaymentMethodRef string
	IdempotencyKey   string
}

// UpdateSubscriptionPlanResult carries the opaque refs and the mapped
// status (closed vocabulary).
type UpdateSubscriptionPlanResult struct {
	SubscriptionRef string
	Status          string
}

// CancelSubscriptionRequest carries the ref and the caller key.
type CancelSubscriptionRequest struct {
	SubscriptionRef string
	IdempotencyKey  string
}

// CancelSubscriptionResult carries the opaque ref and mapped status.
type CancelSubscriptionResult struct {
	SubscriptionRef string
	Status          string
}

// SubscriptionStatusRequest carries the ref; no key rides a read.
type SubscriptionStatusRequest struct {
	SubscriptionRef string
}

// SubscriptionStatusResult carries the opaque ref and mapped status.
type SubscriptionStatusResult struct {
	SubscriptionRef string
	Status          string
}

// CreateUnactivatedSubscriptionRequest carries the customer ref, the
// opaque plan cell (the tenant's `plan` value verbatim) and the
// caller-minted key. There is NO PaymentMethodRef by construction —
// the shell is deliberately unactivated (ADR-027b D9/D10).
type CreateUnactivatedSubscriptionRequest struct {
	CustomerRef    string
	PlanKey        string
	IdempotencyKey string
}

// CreateUnactivatedSubscriptionResult carries the opaque refs and the
// mapped status (closed vocabulary — always `incomplete` for a shell).
// FirstInvoiceRef is the opaque ref of the first Invoice Stripe creates
// as part of the subscription itself under `default_incomplete` — this
// IS the ADR-027b D1 "first Invoice". It is surfaced here, NOT persisted
// (D10: invoice-ref persistence is Deferred row 6), and is never a
// decision input. An absent ref is a deterministic refusal: no first
// Invoice means the ruled three-artefact shell was not produced.
type CreateUnactivatedSubscriptionResult struct {
	SubscriptionRef string
	Status          string
	FirstInvoiceRef string
}

// StripeSubscriptionPort is the Stripe-backed SubscriptionPort — a
// thin struct over the account hop (D9), per-instance policy, no
// shared state with sibling ports, no webhook material.
type StripeSubscriptionPort struct {
	client     *stripe.Client
	policy     *stripeCallPolicy
	clock      Clock
	apiHeaders map[string][]string
	accountRef string
}

var _ SubscriptionPort = (*StripeSubscriptionPort)(nil)

// NewSubscriptionPort constructs the thin subscription port over a hop
// already built by NewAccount. It performs no second credential pass,
// carries no webhook secret at all, and builds its own per-instance
// resilience policy (never one account-wide policy instance).
func NewSubscriptionPort(acct *Account) (*StripeSubscriptionPort, error) {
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
	return &StripeSubscriptionPort{
		client:     acct.client,
		policy:     policy,
		clock:      acct.clock,
		apiHeaders: apiHeaders,
		accountRef: acct.accountRef,
	}, nil
}

func (p *StripeSubscriptionPort) apiParams(idempotencyKey string) stripe.Params {
	// Mirror of *StripePort.apiParams: pinned Stripe-Version header; the
	// caller-minted key rides request-level verbatim; this port never
	// mints, rewrites or drops keys.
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

// mapSubscriptionStatus maps the closed Status-Form vocabulary; every
// provider value outside the five is a deterministic error — never a
// fabricated port status (trialing / incomplete_expired / paused and
// anything unknown surface as a deterministic error at this seam).
func mapSubscriptionStatus(s string) (string, error) {
	switch s {
	case SubscriptionActive, SubscriptionPastDue, SubscriptionCanceled, SubscriptionUnpaid, SubscriptionIncomplete:
		return s, nil
	default:
		return "", errors.New("payments: unmapped provider status")
	}
}

// resolveSellablePrice finds EXACTLY ONE active sellable Price whose
// metadata.plan_key equals the requested cell (the D5 charge-site
// format decision: the Price is the only place a price lives, keyed
// by metadata). Zero or multiple hits are deterministic refusals —
// the seam never guesses, never amount-matches, never nickname-
// matches. The returned Price double-checks the metadata cell
// (defense in depth over search indexing lag).
func (p *StripeSubscriptionPort) resolveSellablePrice(ctx context.Context, planKey string) (*stripe.Price, error) {
	if err := stripeSearchQueryValue(planKey); err != nil {
		return nil, fmt.Errorf("payments: invalid plan key: %w", err)
	}
	var resolved *stripe.Price
	err := p.policy.do(ctx, "price_resolve", func(callCtx context.Context) error {
		params := &stripe.PriceSearchParams{}
		params.Query = "metadata['plan_key']:'" + planKey + "' AND active:'true'"
		params.Single = true
		params.Limit = stripe.Int64(5)
		params.Context = callCtx
		list := p.client.V1Prices.Search(callCtx, params)
		if list.Err() != nil {
			return list.Err()
		}
		matches := list.Data()
		switch len(matches) {
		case 0:
			return ErrPlanPriceUnresolved
		case 1:
		default:
			return ErrPlanPriceAmbiguous
		}
		price := matches[0]
		if !price.Active {
			// `active:'true'` in the query governs; a stale-indexed
			// price is re-checked here, fail-closed.
			return ErrPlanPriceUnresolved
		}
		got := strings.TrimSpace(price.Metadata["plan_key"])
		if got != planKey {
			return ErrPlanPriceMetadataMismatch
		}
		resolved = price
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return nil, ErrCircuitOpen
		}
		if errors.Is(err, ErrPlanPriceUnresolved) || errors.Is(err, ErrPlanPriceAmbiguous) || errors.Is(err, ErrPlanPriceMetadataMismatch) {
			return nil, err
		}
		return nil, stripeCallError("resolve sellable price", err)
	}
	return resolved, nil
}

// retrieveSubscription fetches the subscription under the policy;
// 404 maps to ErrNotFound; everything else to a body-free wrapped
// error.
func (p *StripeSubscriptionPort) retrieveSubscription(ctx context.Context, ref string) (*stripe.Subscription, error) {
	var sub *stripe.Subscription
	err := p.policy.do(ctx, "subscription_retrieve", func(callCtx context.Context) error {
		params := &stripe.SubscriptionRetrieveParams{}
		params.Params = p.apiParams("")
		params.Context = callCtx
		var e error
		sub, e = p.client.V1Subscriptions.Retrieve(callCtx, ref, params)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return nil, ErrCircuitOpen
		}
		if stripeNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, stripeCallError("retrieve subscription", err)
	}
	return sub, nil
}

// CreateSubscription attaches a NEW subscription to the customer,
// charged off-session against the PM (the subscription's own
// default_payment_method anchors renewals). The caller key rides
// request-level verbatim.
func (p *StripeSubscriptionPort) CreateSubscription(ctx context.Context, req CreateSubscriptionRequest) (CreateSubscriptionResult, error) {
	if err := RejectPAN(req.CustomerRef, req.PlanKey, req.PaymentMethodRef, req.IdempotencyKey); err != nil {
		return CreateSubscriptionResult{}, err
	}
	customer := strings.TrimSpace(req.CustomerRef)
	pm := strings.TrimSpace(req.PaymentMethodRef)
	plan := strings.TrimSpace(req.PlanKey)
	if customer == "" || pm == "" || plan == "" {
		return CreateSubscriptionResult{}, errors.New("payments: missing customer, plan or payment method ref")
	}
	price, err := p.resolveSellablePrice(ctx, plan)
	if err != nil {
		return CreateSubscriptionResult{}, err
	}
	cparams := &stripe.SubscriptionCreateParams{
		Customer:             stripe.String(customer),
		Items:                []*stripe.SubscriptionCreateItemParams{{Price: stripe.String(price.ID)}},
		DefaultPaymentMethod: stripe.String(pm),
	}
	cparams.Params = p.apiParams(req.IdempotencyKey)
	var sub *stripe.Subscription
	err = p.policy.do(ctx, "subscription_create", func(callCtx context.Context) error {
		cparams.Context = callCtx
		var e error
		sub, e = p.client.V1Subscriptions.Create(callCtx, cparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return CreateSubscriptionResult{}, ErrCircuitOpen
		}
		return CreateSubscriptionResult{}, stripeCallError("create subscription", err)
	}
	status, err := mapSubscriptionStatus(string(sub.Status))
	if err != nil {
		return CreateSubscriptionResult{}, err
	}
	return CreateSubscriptionResult{SubscriptionRef: sub.ID, Status: status}, nil
}

// CreateUnactivatedSubscription creates the structural shell behind the
// adapter. It resolves the sellable Price through the same seam as the
// charged path, but sets NO default_payment_method and pins
// `payment_behavior=default_incomplete` (user ruling 2026-11-20, verbatim
// Stripe docs): when the first invoice requires payment Stripe creates
// the Subscription with status `incomplete` WITHOUT attempting payment,
// and the resulting first Invoice carries `auto_advance=false` — no
// automatic payment attempt, no retry, no finalize, no charge, no
// entitlement (ADR-027b D1/D10). That auto-created first Invoice IS the
// D1 artefact; no second explicit invoice create is made (it was the
// HTTP 400 resource_missing source). The caller key rides request-level
// verbatim; a mapped state other than `incomplete`, or a missing first
// Invoice ref, is a deterministic refusal — never a disguised charge.
func (p *StripeSubscriptionPort) CreateUnactivatedSubscription(ctx context.Context, req CreateUnactivatedSubscriptionRequest) (CreateUnactivatedSubscriptionResult, error) {
	if err := RejectPAN(req.CustomerRef, req.PlanKey, req.IdempotencyKey); err != nil {
		return CreateUnactivatedSubscriptionResult{}, err
	}
	customer := strings.TrimSpace(req.CustomerRef)
	plan := strings.TrimSpace(req.PlanKey)
	if customer == "" || plan == "" {
		return CreateUnactivatedSubscriptionResult{}, errors.New("payments: missing customer or plan ref for shell subscription")
	}
	price, err := p.resolveSellablePrice(ctx, plan)
	if err != nil {
		return CreateUnactivatedSubscriptionResult{}, err
	}
	cparams := &stripe.SubscriptionCreateParams{
		Customer:        stripe.String(customer),
		Items:           []*stripe.SubscriptionCreateItemParams{{Price: stripe.String(price.ID)}},
		PaymentBehavior: stripe.String("default_incomplete"),
		// Explicit, not merely the SDK default: payment_behavior applies
		// only to charge_automatically, and send_invoice would
		// auto-activate the subscription (Stripe marks send_invoice
		// subscriptions active regardless of invoice status) — breaking
		// D10's `incomplete` pin. default_incomplete + charge_automatically
		// is the shape that yields `incomplete` with NO payment attempt;
		// the resulting first Invoice has auto_advance=false.
		CollectionMethod: stripe.String(string(stripe.SubscriptionCollectionMethodChargeAutomatically)),
	}
	cparams.Params = p.apiParams(req.IdempotencyKey)
	var sub *stripe.Subscription
	err = p.policy.do(ctx, "shell_subscription_create", func(callCtx context.Context) error {
		cparams.Context = callCtx
		var e error
		sub, e = p.client.V1Subscriptions.Create(callCtx, cparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return CreateUnactivatedSubscriptionResult{}, ErrCircuitOpen
		}
		return CreateUnactivatedSubscriptionResult{}, stripeCallError("create unactivated subscription", err)
	}
	status, err := mapSubscriptionStatus(string(sub.Status))
	if err != nil {
		return CreateUnactivatedSubscriptionResult{}, err
	}
	if status != SubscriptionIncomplete {
		// The shell must be unactivated; any other mapped state is a
		// deterministic refusal, never a charged subscription pretending
		// to be a shell (ADR-027b D1/D5).
		return CreateUnactivatedSubscriptionResult{}, errors.New("payments: shell subscription is not incomplete")
	}
	// default_incomplete makes Stripe create the first Invoice at
	// subscription creation (LatestInvoice is the expandable ref). No
	// second invoice create is performed — that call was the no-PM 400
	// source. A missing ref means the ruled shell is incomplete; refuse
	// closed, and never persist this ref (D10 Deferred row 6).
	if sub.LatestInvoice == nil || strings.TrimSpace(sub.LatestInvoice.ID) == "" {
		return CreateUnactivatedSubscriptionResult{}, errors.New("payments: shell subscription carries no first invoice")
	}
	return CreateUnactivatedSubscriptionResult{
		SubscriptionRef: sub.ID,
		Status:          status,
		FirstInvoiceRef: sub.LatestInvoice.ID,
	}, nil
}

// UpdateSubscriptionPlan swaps the attached Price for the resolved
// sellable Price of the requested plan cell and re-pins the PM as
// default_payment_method (attach/swap-not-create on re-entry). If the
// subscription already carries the resolved price and PM, the swap is
// a deterministic no-op returning the current mapped status.
func (p *StripeSubscriptionPort) UpdateSubscriptionPlan(ctx context.Context, req UpdateSubscriptionPlanRequest) (UpdateSubscriptionPlanResult, error) {
	if err := RejectPAN(req.SubscriptionRef, req.PlanKey, req.PaymentMethodRef, req.IdempotencyKey); err != nil {
		return UpdateSubscriptionPlanResult{}, err
	}
	subRef := strings.TrimSpace(req.SubscriptionRef)
	pm := strings.TrimSpace(req.PaymentMethodRef)
	plan := strings.TrimSpace(req.PlanKey)
	if subRef == "" || pm == "" || plan == "" {
		return UpdateSubscriptionPlanResult{}, errors.New("payments: missing subscription, plan or payment method ref")
	}
	sub, err := p.retrieveSubscription(ctx, subRef)
	if err != nil {
		return UpdateSubscriptionPlanResult{}, err
	}
	price, err := p.resolveSellablePrice(ctx, plan)
	if err != nil {
		return UpdateSubscriptionPlanResult{}, err
	}
	var itemID string
	if sub.Items != nil && len(sub.Items.Data) > 0 {
		item := sub.Items.Data[0]
		if item != nil {
			itemID = item.ID
		}
	}
	currentPrice := ""
	if sub.Items != nil && len(sub.Items.Data) > 0 {
		if item := sub.Items.Data[0]; item != nil && item.Price != nil {
			currentPrice = item.Price.ID
		}
	}
	currentPM := ""
	if sub.DefaultPaymentMethod != nil {
		currentPM = sub.DefaultPaymentMethod.ID
	}
	currentStatus, err := mapSubscriptionStatus(string(sub.Status))
	if err != nil {
		return UpdateSubscriptionPlanResult{}, err
	}
	if currentPrice == price.ID && currentPM == pm {
		// Attach/swap no-op: the swap is already in place; replays land
		// here deterministically.
		return UpdateSubscriptionPlanResult{SubscriptionRef: sub.ID, Status: currentStatus}, nil
	}
	uparams := &stripe.SubscriptionUpdateParams{
		DefaultPaymentMethod: stripe.String(pm),
	}
	if itemID != "" {
		uparams.Items = []*stripe.SubscriptionUpdateItemParams{{
			ID:    stripe.String(itemID),
			Price: stripe.String(price.ID),
		}}
	} else {
		// Subscription with no items cannot be price-swapped honestly.
		return UpdateSubscriptionPlanResult{}, errors.New("payments: subscription carries no items to swap")
	}
	uparams.Params = p.apiParams(req.IdempotencyKey)
	var updated *stripe.Subscription
	err = p.policy.do(ctx, "subscription_update", func(callCtx context.Context) error {
		uparams.Context = callCtx
		var e error
		updated, e = p.client.V1Subscriptions.Update(callCtx, subRef, uparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return UpdateSubscriptionPlanResult{}, ErrCircuitOpen
		}
		return UpdateSubscriptionPlanResult{}, stripeCallError("update subscription", err)
	}
	status, err := mapSubscriptionStatus(string(updated.Status))
	if err != nil {
		return UpdateSubscriptionPlanResult{}, err
	}
	return UpdateSubscriptionPlanResult{SubscriptionRef: updated.ID, Status: status}, nil
}

// CancelSubscription cancels the subscription. The caller key rides
// request-level verbatim; canceling an unknown ref is ErrNotFound,
// never a fabricated cancel.
func (p *StripeSubscriptionPort) CancelSubscription(ctx context.Context, req CancelSubscriptionRequest) (CancelSubscriptionResult, error) {
	if err := RejectPAN(req.SubscriptionRef, req.IdempotencyKey); err != nil {
		return CancelSubscriptionResult{}, err
	}
	subRef := strings.TrimSpace(req.SubscriptionRef)
	if subRef == "" {
		return CancelSubscriptionResult{}, errors.New("payments: missing subscription ref")
	}
	cparams := &stripe.SubscriptionCancelParams{}
	cparams.Params = p.apiParams(req.IdempotencyKey)
	var canceled *stripe.Subscription
	err := p.policy.do(ctx, "subscription_cancel", func(callCtx context.Context) error {
		cparams.Context = callCtx
		var e error
		canceled, e = p.client.V1Subscriptions.Cancel(callCtx, subRef, cparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return CancelSubscriptionResult{}, ErrCircuitOpen
		}
		if stripeNotFound(err) {
			return CancelSubscriptionResult{}, ErrNotFound
		}
		return CancelSubscriptionResult{}, stripeCallError("cancel subscription", err)
	}
	status, err := mapSubscriptionStatus(string(canceled.Status))
	if err != nil {
		return CancelSubscriptionResult{}, err
	}
	return CancelSubscriptionResult{SubscriptionRef: canceled.ID, Status: status}, nil
}

// ResolveSellablePrice is the read-only corroboration the confirm-time
// seam consumes (TKT-316g, ADR-012a D5/D6): the plan cell must resolve to
// exactly one active sellable Price whose metadata.plan_key equals it.
// It returns the deterministic resolution refusal verbatim
// (ErrPlanPriceUnresolved / ErrPlanPriceAmbiguous /
// ErrPlanPriceMetadataMismatch), never a guess and never a mutation. It is
// deliberately NOT part of the ruled four-verb SubscriptionPort interface:
// only the concrete Stripe port exposes this corroboration, and only the
// composition wiring seam consumes it (never a handler, never a per-request
// path).
func (p *StripeSubscriptionPort) ResolveSellablePrice(ctx context.Context, planKey string) error {
	_, err := p.resolveSellablePrice(ctx, planKey)
	return err
}

// SubscriptionStatus reads the mapped provider state through the
// closed vocabulary. Unknown provider states are a deterministic
// error, never a fabricated port status.
func (p *StripeSubscriptionPort) SubscriptionStatus(ctx context.Context, req SubscriptionStatusRequest) (SubscriptionStatusResult, error) {
	if err := RejectPAN(req.SubscriptionRef); err != nil {
		return SubscriptionStatusResult{}, err
	}
	subRef := strings.TrimSpace(req.SubscriptionRef)
	if subRef == "" {
		return SubscriptionStatusResult{}, errors.New("payments: missing subscription ref")
	}
	sub, err := p.retrieveSubscription(ctx, subRef)
	if err != nil {
		return SubscriptionStatusResult{}, err
	}
	status, err := mapSubscriptionStatus(string(sub.Status))
	if err != nil {
		return SubscriptionStatusResult{}, err
	}
	return SubscriptionStatusResult{SubscriptionRef: sub.ID, Status: status}, nil
}
