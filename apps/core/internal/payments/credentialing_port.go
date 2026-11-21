// Sibling port: the credentialing surface (ADR-047 D-Ext-Cred, cut at
// the TKT-316g dispatch, 2026-11-15; D-Pan-boundary pinned at the
// same dispatch).
//
// The credentialing port is the one sibling ADJACENT to the card-entry
// edge — the SetupIntent confirm happens client-side via Stripe
// Elements; our core never holds a PAN. It carries the same no-PAN
// assertion as the deposit family with the adjacency reason recorded,
// and — per the D-Pan-boundary pin at this dispatch — RejectPAN-class
// entry assertions on every string field crossing the Stripe edge
// (payment_method_id, the caller-minted idempotency key, customer
// refs). PAN never appears here; the pm never leaves the tenant's
// bank side; nothing in this file is logged anywhere.
//
// Placement (ADR-047 D9): thin struct over the shared per-account
// hop (NewAccount) — one custody pass per account, N thin ports.
// This port owns no webhook path and carries no webhook material at
// all (ADR-047 D6(a)): its surface is GetOrCreateCustomer /
// CreateSetupIntent / SavePaymentMethod — no IngestWebhook entry, so
// no webhook secret is read, stored, or required anywhere in this
// file. Construction goes through the hop at the composition root;
// this package never unwraps credentials (the unwrap stays at the
// wiring seam — TKT-316j/k).
//
// Closed vocabulary (pinned at this dispatch, ADR-047 D4): the SetupIntent
// states map one-to-one; every other provider value is
// a deterministic error, never a fabricated port vocabulary.
package payments

import (
	"context"
	"errors"
	"fmt"
	"strings"

	stripe "github.com/stripe/stripe-go/v87"
)

// CredentialingPort is the closed credentialing surface. No other
// value is legal; no caller may treat an unknown port response as
// accepted.
type CredentialingPort interface {
	// GetOrCreateCustomer resolves the tenant-anchored platform customer
	// (metadata tenant_id = the canonical tenants.id). Exactly one hit
	// returns it; zero hits create it (caller key rides request-level);
	// more than one is a deterministic refusal — the custody
	// never guesses.
	GetOrCreateCustomer(ctx context.Context, req GetOrCreateCustomerRequest) (GetOrCreateCustomerResult, error)
	// CreateSetupIntent mints a SetupIntent against the customer. No
	// PAN ever transits this call; the client confirms via Elements.
	CreateSetupIntent(ctx context.Context, req CreateSetupIntentRequest) (CreateSetupIntentResult, error)
	// SavePaymentMethod attaches the confirmed PaymentMethod to the
	// customer. The attach is idempotent at Stripe; a same-customer
	// re-attach of an attached pm is the replay shape.
	SavePaymentMethod(ctx context.Context, req SavePaymentMethodRequest) (SavePaymentMethodResult, error)
	// UpdateCustomerDetails attaches the FA-step-entered name + email to
	// the SAME founder-minted platform Customer (ADR-027b D8, D15/D16,
	// Deferred row 7 — successor ruling 2026-11-21). It operates the
	// existing Customer; it never mints one and never switches account
	// context. Name/email are PII: Stripe only, never logged, audited,
	// echoed, persisted or placed in Stripe metadata. The caller key
	// rides request-level verbatim (idempotent replay), never metadata.
	// Fail closed on a missing customer ref, malformed email, adapter
	// error or an open circuit — no fabricated success.
	UpdateCustomerDetails(ctx context.Context, req UpdateCustomerDetailsRequest) (UpdateCustomerDetailsResult, error)
	// CreateShellCustomer mints (or resolves) the email-less structural
	// Customer for the SaaS-lane shell (ADR-027b D9/D15/D16): tenant-id
	// metadata only — no email, no payment method, no shipping, no
	// address. The email is attached later at the FA payment step, a
	// deferred act (D15/D16), never here. Replay-safe by tenant-id
	// search and the caller-minted key.
	CreateShellCustomer(ctx context.Context, req CreateShellCustomerRequest) (CreateShellCustomerResult, error)
}

// GetOrCreateCustomerRequest keys the get-or-create to the canonical
// tenants.id. IdempotencyKey is caller-minted (one per save intent;
// never re-minted per click) and rides request-level on the create
// leg only — never in Stripe metadata, never logged, never persisted
// here.
type GetOrCreateCustomerRequest struct {
	TenantID       string
	IdempotencyKey string
}

// GetOrCreateCustomerResult carries the opaque customer ref.
type GetOrCreateCustomerResult struct {
	CustomerRef string
}

// CreateSetupIntentRequest carries the customer ref and the caller
// key (request-level). The client_secret returned in the result is
// never logged anywhere in this package.
type CreateSetupIntentRequest struct {
	CustomerRef    string
	IdempotencyKey string
}

// CreateSetupIntentResult carries the opaque refs and the client
// secret — nothing else. Status is the closed SetupIntent vocabulary.
type CreateSetupIntentResult struct {
	SetupIntentRef string
	ClientSecret   string
	Status         string
}

// SavePaymentMethodRequest carries the customer ref, the PM ref and
// the caller key (request-level). PaymentMethodRef is asserted
// PAN-free at the boundary (RejectPAN) — a pm_…-class ref is opaque.
type SavePaymentMethodRequest struct {
	CustomerRef      string
	PaymentMethodRef string
	IdempotencyKey   string
}

// SavePaymentMethodResult carries the opaque refs only.
type SavePaymentMethodResult struct {
	PaymentMethodRef string
	CustomerRef      string
}

// UpdateCustomerDetailsRequest carries the opaque Customer ref resolved
// by GetOrCreateCustomer (D8 — one founder Customer) plus the OPTIONAL
// name/email entered by the FA user on the Stripe Payment Element. All
// four fields are asserted PAN-free at the boundary (RejectPAN). An
// empty Name/Email means "not supplied" and is a verified no-op; a
// non-empty malformed email is a deterministic refusal. IdempotencyKey
// is caller-minted and rides request-level only — never in metadata,
// never logged.
type UpdateCustomerDetailsRequest struct {
	CustomerRef    string
	Name           string
	Email          string
	IdempotencyKey string
}

// UpdateCustomerDetailsResult carries the opaque Customer ref only and
// whether a Stripe update was actually issued (false = verified no-op
// when nothing was supplied). No PII is ever returned.
type UpdateCustomerDetailsResult struct {
	CustomerRef string
	Updated     bool
}

// CreateShellCustomerRequest carries only the canonical tenant anchor
// and the caller-minted idempotency key. There is deliberately NO email
// field (ADR-027b D16) — the Customer is email-less at mint; the email
// enters later on the FA payment step under a separate ruling.
type CreateShellCustomerRequest struct {
	TenantID       string
	IdempotencyKey string
}

// CreateShellCustomerResult carries the opaque customer ref only.
type CreateShellCustomerResult struct {
	CustomerRef string
}

// StripeCredentialingPort is the Stripe-backed CredentialingPort — a
// thin struct over the account hop (D9), per-instance policy, no
// shared state with sibling ports, no webhook material.
type StripeCredentialingPort struct {
	client     *stripe.Client
	policy     *stripeCallPolicy
	clock      Clock
	apiHeaders map[string][]string
	accountRef string
}

var _ CredentialingPort = (*StripeCredentialingPort)(nil)

// NewCredentialingPort constructs the thin credentialing port over a
// hop already built by NewAccount. It performs no second credential
// pass, carries no webhook secret at all, and builds its own
// per-instance resilience policy (a deposit-lane outage never trips
// this port's breaker, and vice versa).
func NewCredentialingPort(acct *Account) (*StripeCredentialingPort, error) {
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
	return &StripeCredentialingPort{
		client:     acct.client,
		policy:     policy,
		clock:      acct.clock,
		apiHeaders: apiHeaders,
		accountRef: acct.accountRef,
	}, nil
}

// stripeSearchQueryValue bounds what may be interpolated into a Stripe
// Search Query literal: printable ASCII, no single quote, no
// backslash, bounded length. Anything else is a deterministic refusal
// — a query string is code, never built blindly.
func stripeSearchQueryValue(s string) error {
	if s == "" {
		return errors.New("payments: empty search query value")
	}
	if len(s) > 200 {
		return errors.New("payments: search query value too long")
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7e || c == '\'' || c == '\\' {
			return errors.New("payments: search query value carries unsafe material")
		}
	}
	return nil
}

// customerEmailMax bounds the FA-entered email (the ops wire boundary
// admits the same printable shape); a longer value fails closed rather
// than minting an oversized Stripe field.
const customerEmailMax = 254

// normalizeCustomerEmail applies the NormalizeEmail fold (TrimSpace +
// ToLower) and a strict, fail-closed shape check consistent with the ops
// boundary regex `^[^\s@]+@[^\s@]+\.[^\s@]+$`. Empty means "not supplied"
// (not an error); a non-empty malformed or oversized value is a
// deterministic refusal. The value is PII — never logged or echoed.
func normalizeCustomerEmail(raw string) (email string, supplied bool, err error) {
	folded := strings.ToLower(strings.TrimSpace(raw))
	if folded == "" {
		return "", false, nil
	}
	if len(folded) > customerEmailMax || strings.ContainsAny(folded, " \t\r\n") {
		return "", false, errors.New("payments: malformed customer email")
	}
	at := strings.LastIndexByte(folded, '@')
	if at <= 0 || at == len(folded)-1 || strings.Contains(folded[:at], "@") {
		return "", false, errors.New("payments: malformed customer email")
	}
	local, domain := folded[:at], folded[at+1:]
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") ||
		!strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") ||
		strings.Contains(domain, "..") {
		return "", false, errors.New("payments: malformed customer email")
	}
	return folded, true, nil
}

// mapSetupIntentStatus maps the closed Status-Form vocabulary; every
// provider value outside the six is a deterministic error.
func mapSetupIntentStatus(s string) (string, error) {
	switch s {
	case
		"requires_payment_method",
		"requires_confirmation",
		"requires_action",
		"processing",
		"canceled",
		"succeeded":
		return s, nil
	default:
		return "", errors.New("payments: unmapped provider status")
	}
}

// GetOrCreateCustomer searches by metadata tenant_id (the canonical
// tenants.id, server-side value) and returns exactly one customer,
// creating it only on a confident zero-hit read. Multiple hits are a
// deterministic refusal — the custody never guesses. The create
// carries the caller key request-level; the search (a read) does
// not, and no key ever enters metadata.
func (p *StripeCredentialingPort) GetOrCreateCustomer(ctx context.Context, req GetOrCreateCustomerRequest) (GetOrCreateCustomerResult, error) {
	if err := RejectPAN(req.TenantID, req.IdempotencyKey); err != nil {
		return GetOrCreateCustomerResult{}, err
	}
	if err := stripeSearchQueryValue(req.TenantID); err != nil {
		return GetOrCreateCustomerResult{}, err
	}
	var found *stripe.Customer
	searchErr := p.policy.do(ctx, "customer_lookup", func(callCtx context.Context) error {
		params := &stripe.CustomerSearchParams{}
		params.Query = "metadata['tenant_id']:'" + req.TenantID + "'"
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
			return errors.New("payments: ambiguous customer found for tenant anchor")
		}
	})
	if searchErr != nil {
		if errors.Is(searchErr, ErrCircuitOpen) {
			return GetOrCreateCustomerResult{}, ErrCircuitOpen
		}
		return GetOrCreateCustomerResult{}, stripeCallError("get-or-create customer lookup", searchErr)
	}
	if found != nil {
		return GetOrCreateCustomerResult{CustomerRef: found.ID}, nil
	}
	cparams := &stripe.CustomerCreateParams{
		Metadata: map[string]string{"tenant_id": req.TenantID},
	}
	cparams.Params = p.apiParams(req.IdempotencyKey)
	var created *stripe.Customer
	err := p.policy.do(ctx, "customer_create", func(callCtx context.Context) error {
		cparams.Context = callCtx
		var e error
		created, e = p.client.V1Customers.Create(callCtx, cparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return GetOrCreateCustomerResult{}, ErrCircuitOpen
		}
		return GetOrCreateCustomerResult{}, stripeCallError("create customer", err)
	}
	return GetOrCreateCustomerResult{CustomerRef: created.ID}, nil
}

func (p *StripeCredentialingPort) apiParams(idempotencyKey string) stripe.Params {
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

// CreateSetupIntent mints the client-confirm SetupIntent against the
// customer. The client_secret is returned to the caller; nothing in
// this file logs, stores or echoes it.
func (p *StripeCredentialingPort) CreateSetupIntent(ctx context.Context, req CreateSetupIntentRequest) (CreateSetupIntentResult, error) {
	if err := RejectPAN(req.CustomerRef, req.IdempotencyKey); err != nil {
		return CreateSetupIntentResult{}, err
	}
	if strings.TrimSpace(req.CustomerRef) == "" {
		return CreateSetupIntentResult{}, errors.New("payments: missing customer ref")
	}
	siparams := &stripe.SetupIntentCreateParams{
		Customer:                  stripe.String(strings.TrimSpace(req.CustomerRef)),
		AllowedPaymentMethodTypes: []*string{stripe.String("card")},
	}
	siparams.Params = p.apiParams(req.IdempotencyKey)
	var si *stripe.SetupIntent
	err := p.policy.do(ctx, "setup_intent_create", func(callCtx context.Context) error {
		siparams.Context = callCtx
		var e error
		si, e = p.client.V1SetupIntents.Create(callCtx, siparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return CreateSetupIntentResult{}, ErrCircuitOpen
		}
		return CreateSetupIntentResult{}, stripeCallError("create setup intent", err)
	}
	status, err := mapSetupIntentStatus(string(si.Status))
	if err != nil {
		return CreateSetupIntentResult{}, err
	}
	return CreateSetupIntentResult{
		SetupIntentRef: si.ID,
		ClientSecret:   si.ClientSecret,
		Status:         status,
	}, nil
}

// SavePaymentMethod attaches the confirmed pm to the customer at
// Stripe. The attach is idempotent at Stripe; attaching an already
// attached pm to the SAME customer returns the pm object again, and
// the key rides request-level verbatim. Nothing else is set — the
// subscription (not this call) anchors renewals via its own
// default_payment_method.
func (p *StripeCredentialingPort) SavePaymentMethod(ctx context.Context, req SavePaymentMethodRequest) (SavePaymentMethodResult, error) {
	if err := RejectPAN(req.CustomerRef, req.PaymentMethodRef, req.IdempotencyKey); err != nil {
		return SavePaymentMethodResult{}, err
	}
	customer := strings.TrimSpace(req.CustomerRef)
	pm := strings.TrimSpace(req.PaymentMethodRef)
	if customer == "" || pm == "" {
		return SavePaymentMethodResult{}, fmt.Errorf("payments: missing customer or payment method ref")
	}
	aparams := &stripe.PaymentMethodAttachParams{
		Customer: stripe.String(customer),
	}
	aparams.Params = p.apiParams(req.IdempotencyKey)
	var attached *stripe.PaymentMethod
	err := p.policy.do(ctx, "payment_method_attach", func(callCtx context.Context) error {
		aparams.Context = callCtx
		var e error
		attached, e = p.client.V1PaymentMethods.Attach(callCtx, pm, aparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return SavePaymentMethodResult{}, ErrCircuitOpen
		}
		return SavePaymentMethodResult{}, stripeCallError("attach payment method", err)
	}
	if attached != nil && attached.Customer != nil && attached.Customer.ID != "" &&
		attached.Customer.ID != customer {
		// A pm attached elsewhere is never re-homed silently.
		return SavePaymentMethodResult{}, errors.New("payments: payment method attached to another customer")
	}
	return SavePaymentMethodResult{
		PaymentMethodRef: pm,
		CustomerRef:      customer,
	}, nil
}

// UpdateCustomerDetails attaches the FA-step-entered name + email to the
// founder-minted platform Customer via V1Customers.Update, under the
// existing per-instance resilience policy. It never mints a Customer and
// never switches account context (ADR-027b D8). The caller key rides
// request-level verbatim (idempotent replay), never metadata. The email
// is folded (TrimSpace + ToLower) and strictly shape-checked before it
// reaches Stripe; name/email are never logged, echoed or persisted.
// Missing ref / malformed email / adapter error / open circuit all fail
// closed — no fabricated success.
func (p *StripeCredentialingPort) UpdateCustomerDetails(ctx context.Context, req UpdateCustomerDetailsRequest) (UpdateCustomerDetailsResult, error) {
	if err := RejectPAN(req.CustomerRef, req.Name, req.Email, req.IdempotencyKey); err != nil {
		return UpdateCustomerDetailsResult{}, err
	}
	customer := strings.TrimSpace(req.CustomerRef)
	if customer == "" {
		return UpdateCustomerDetailsResult{}, errors.New("payments: missing customer ref")
	}
	name := strings.TrimSpace(req.Name)
	email, hasEmail, err := normalizeCustomerEmail(req.Email)
	if err != nil {
		return UpdateCustomerDetailsResult{}, err
	}
	if name == "" && !hasEmail {
		// Nothing was supplied on the Element: a verified no-op, no
		// Stripe call (old clients / a replay with an empty body).
		return UpdateCustomerDetailsResult{CustomerRef: customer, Updated: false}, nil
	}
	// v87's V1Customers.Update takes CustomerUpdateParams (the create-side
	// CustomerParams has no Update overload in this SDK version).
	params := &stripe.CustomerUpdateParams{}
	if name != "" {
		params.Name = stripe.String(name)
	}
	if hasEmail {
		params.Email = stripe.String(email)
	}
	params.Params = p.apiParams(req.IdempotencyKey)
	var updated *stripe.Customer
	err = p.policy.do(ctx, "customer_update", func(callCtx context.Context) error {
		params.Context = callCtx
		var e error
		updated, e = p.client.V1Customers.Update(callCtx, customer, params)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return UpdateCustomerDetailsResult{}, ErrCircuitOpen
		}
		return UpdateCustomerDetailsResult{}, stripeCallError("update customer details", err)
	}
	if updated == nil || updated.ID == "" {
		return UpdateCustomerDetailsResult{}, errors.New("payments: customer update returned no ref")
	}
	return UpdateCustomerDetailsResult{CustomerRef: updated.ID, Updated: true}, nil
}

// CreateShellCustomer mints the email-less structural Customer behind
// the adapter. It IS the tenant-anchored Stripe Customer (tenant-id
// metadata only, no email/PM/shipping/address): the shared get-or-create
// path already carries exactly the D9/D15/D16 shape, the caller key
// request-level, the tenant-id search for replay reuse and the closed
// custody/error posture. Reusing it keeps ONE customer-create path —
// the shared spine is never forked (ADR-047 D2). No email parameter
// exists at this verb (D16), and nothing here logs an identifier.
func (p *StripeCredentialingPort) CreateShellCustomer(ctx context.Context, req CreateShellCustomerRequest) (CreateShellCustomerResult, error) {
	got, err := p.GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{
		TenantID:       req.TenantID,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return CreateShellCustomerResult{}, err
	}
	return CreateShellCustomerResult{CustomerRef: got.CustomerRef}, nil
}
