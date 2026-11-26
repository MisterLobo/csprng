package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/csprng/core/internal/coreexit"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
)

// Credentials carries everything the adapter needs, supplied by the caller.
type Credentials struct {
	APIKey         string         // Stripe API key; flavor-agnostic (test or live); explicit, non-placeholder required
	WebhookSecret  string         // this instance's webhook secret (plaintext at this seam; see custody note)
	PerCallTimeout *time.Duration // nil ⇒ closed constant defaultPerCallTimeout (10 * time.Second); non-nil with ≤ 0 ⇒ construction refuses at build time
	AccountRef     string         // opaque caller-supplied id for breaker naming + log attribution; never tid, never APIKey, never PII; empty ⇒ `account_ref="unknown"`, `breakerName="payments/unknown"`
	// APIOnly marks a hop for thin API-only ports that never verify webhooks
	// (the tenant consumer customer + credentialing pair). When true,
	// WebhookSecret may be empty and is forced empty: no fabricated webhook
	// material ever enters the hop. Default false keeps the deposit/webhook
	// contract byte-identical.
	APIOnly    bool
	BaseURL    string       // optional test seam (stub server); empty = api.stripe.com
	HTTPClient *http.Client // optional test seam (stub RoundTripper)
	Clock      Clock        // optional; nil defaults to WallClock()
}

// ErrUnhandledWebhookEvent is returned by IngestWebhook for any event
// type outside the closed mapping (payment_intent.succeeded,
// payment_intent.payment_failed, charge.refunded). No Transition is
// produced; the ingress layer owns the acknowledgement class.
var ErrUnhandledWebhookEvent = errors.New("payments: webhook event type not handled")

// StripePort is the universal Stripe-backed PaymentPort. It is a thin
// struct over the account hop's handle (NewAccount): constructed per
// account instance, sharing the account's client and pinned header set
// but owning its own resilience policy and replay ledger. It shares no
// state with other instances; there is no tenant resolver, no tid,
// no account-class discriminator anywhere in this type.
type StripePort struct {
	mu            sync.Mutex
	client        *stripe.Client
	policy        *stripeCallPolicy
	clock         Clock
	webhookSecret string
	apiHeaders    map[string][]string
	accountRef    string
	seen          map[string]Transition
}

var _ PaymentPort = (*StripePort)(nil)

// NewDepositPort constructs the deposit PaymentPort over the account
// hop's handle. It is thin: the fail-closed refusal already happened in
// NewAccount, so this performs no second credential pass. The port
// builds its own resilience policy over the shared handle (never one
// account-wide instance) and owns its replay ledger; neither lives on
// the account handle.
func NewDepositPort(acct *Account) (*StripePort, error) {
	if acct == nil {
		return nil, errors.New("refusing to build: nil account handle")
	}
	policy, err := newStripeCallPolicy(acct.accountRef, acct.timeout, stripeAttemptClassify)
	if err != nil {
		return nil, err
	}
	return &StripePort{
		client:        acct.client,
		policy:        policy,
		clock:         acct.clock,
		webhookSecret: acct.webhookSecret,
		apiHeaders:    acct.apiHeaders,
		accountRef:    acct.accountRef,
		seen:          make(map[string]Transition),
	}, nil
}

// NewStripePort builds a fail-closed Stripe port for one account. It
// refuses, with no port and no fallback instance, when the API key is
// empty/whitespace/placeholder, the webhook secret is
// empty/whitespace, or the optional PerCallTimeout is non-positive.
// Construction is flavor-agnostic: no validation, detection, or
// prefixing logic inspects the key flavor; live-key capability is
// present for the cutover but this lane pins no flavor preference.
//
// NewStripePort is the compatibility path: it routes through the
// account hop (NewAccount → NewDepositPort), one custody pass per
// account. Retained for compatibility; its name, signature, semantics
// and error vocabulary are unchanged.
func NewStripePort(c Credentials) (*StripePort, error) {
	acct, err := NewAccount(c)
	if err != nil {
		return nil, err
	}
	return NewDepositPort(acct)
}

// apiParams builds per-call params carrying the pinned Stripe-Version
// header and, for mutating calls, the caller-minted Idempotency-Key
// verbatim. The adapter never mints, rewrites or drops keys.
func (p *StripePort) apiParams(idempotencyKey string) stripe.Params {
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

// stripeAttemptClassify classifies one failed Stripe attempt. Transport
// failures, HTTP 429 and HTTP 5xx (as surfaced by stripe-go) are failure
// units; caller cancellation and every HTTP 4xx semantic response are
// denylist-class. Retry-After is extracted from the Stripe error's
// LastResponse headers when present (delta-seconds, else HTTP-date).
func stripeAttemptClassify(err error) (failureClass, time.Duration, bool) {
	if err == nil {
		return classDeny, 0, false
	}
	var se *stripe.Error
	if errors.As(err, &se) {
		if se.HTTPStatusCode == http.StatusTooManyRequests || se.HTTPStatusCode >= 500 {
			da, ok := retryAfter(se)
			return classFailureUnit, da, ok
		}
		return classDeny, 0, false
	}
	if errors.Is(err, context.Canceled) {
		// Caller cancellation is not a Stripe failure; never retry,
		// never count.
		return classDeny, 0, false
	}
	// No HTTP answer (network/DNS/timeout — including our own per-call
	// deadline, which surfaces as context.DeadlineExceeded): transport
	// class.
	return classFailureUnit, 0, false
}

// retryAfter extracts Retry-After from a Stripe error's LastResponse,
// accepting delta-seconds or an HTTP-date. ok=false means absent/unparseable.
func retryAfter(se *stripe.Error) (time.Duration, bool) {
	if se == nil || se.LastResponse == nil {
		return 0, false
	}
	h := strings.TrimSpace(se.LastResponse.Header.Get("Retry-After"))
	if h == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(h); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := time.Until(t); d > 0 {
			return d, true
		}
	}
	return 0, false
}

// stripeNotFound reports whether err is a Stripe 404 response.
func stripeNotFound(err error) bool {
	var se *stripe.Error
	return errors.As(err, &se) && se.HTTPStatusCode == http.StatusNotFound
}

// stripeCallError renders a call failure without echoing the provider's
// response body (which may carry customer material). Sentinel mapping
// (ErrNotFound/ErrCircuitOpen) happens at call sites before this.
func stripeCallError(op string, err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	var se *stripe.Error
	if errors.As(err, &se) {
		return fmt.Errorf("payments: stripe %s failed (http %d)", op, se.HTTPStatusCode)
	}
	return fmt.Errorf("payments: stripe %s failed (transport)", op)
}

// mapProviderStatus maps the closed provider vocabulary to the port's
// closed vocabulary; anything else is a deterministic error, never a
// fabricated port status.
func mapProviderStatus(s string) (string, error) {
	switch s {
	case "requires_capture":
		return "requires_capture", nil
	case "succeeded":
		return "captured", nil
	case "canceled":
		return "declined", nil
	default:
		return "", errors.New("payments: unmapped provider status")
	}
}

// retrievePI fetches a PaymentIntent under the policy with the pinned
// Stripe-Version header; 404 maps to ErrNotFound, everything else to a
// body-free wrapped error.
func (p *StripePort) retrievePI(ctx context.Context, ref string) (*stripe.PaymentIntent, error) {
	var pi *stripe.PaymentIntent
	err := p.policy.do(ctx, "retrieve", func(callCtx context.Context) error {
		parems := &stripe.PaymentIntentRetrieveParams{}
		parems.Params = p.apiParams("")
		parems.Context = callCtx
		var e error
		pi, e = p.client.V1PaymentIntents.Retrieve(callCtx, ref, parems)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return nil, ErrCircuitOpen
		}
		if stripeNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, stripeCallError("retrieve payment intent", err)
	}
	return pi, nil
}

// checkMismatch compares the caller's amount/currency against the
// Stripe-recorded object.
func checkMismatch(reqAmount int64, reqCurrency string, pi *stripe.PaymentIntent) error {
	if reqAmount != pi.Amount || !strings.EqualFold(strings.TrimSpace(reqCurrency), string(pi.Currency)) {
		return ErrMismatch
	}
	return nil
}

// AuthorizeDeposit creates a PaymentIntent with capture_method=manual
// and returns the provider-issued reference.
func (p *StripePort) AuthorizeDeposit(ctx context.Context, req AuthorizeRequest) (AuthorizeResult, error) {
	if err := RejectPAN(req.BookingRef, req.CustomerRef, req.IdempotencyKey); err != nil {
		return AuthorizeResult{}, err
	}
	cparams := &stripe.PaymentIntentCreateParams{
		Amount:        stripe.Int64(req.AmountMinor),
		Currency:      stripe.String(strings.ToLower(strings.TrimSpace(req.Currency))),
		CaptureMethod: stripe.String("manual"),
		Metadata:      map[string]string{"booking_ref": req.BookingRef, "customer_ref": req.CustomerRef},
	}
	cparams.Params = p.apiParams(req.IdempotencyKey)
	var pi *stripe.PaymentIntent
	err := p.policy.do(ctx, "authorize", func(callCtx context.Context) error {
		cparams.Context = callCtx
		var e error
		pi, e = p.client.V1PaymentIntents.Create(callCtx, cparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return AuthorizeResult{}, ErrCircuitOpen
		}
		return AuthorizeResult{}, stripeCallError("create payment intent", err)
	}
	status, err := mapProviderStatus(string(pi.Status))
	if err != nil {
		return AuthorizeResult{}, err
	}
	if status != "requires_capture" {
		// Only requires_capture is a valid authorize outcome.
		return AuthorizeResult{}, errors.New("payments: unmapped provider status")
	}
	return AuthorizeResult{
		PaymentRef:  pi.ID,
		Status:      status,
		AmountMinor: pi.Amount,
		Currency:    string(pi.Currency),
	}, nil
}

// CaptureDeposit captures a previously authorized (manual-capture)
// PaymentIntent. A capture of a declined (canceled) PaymentIntent is
// refused deterministically with no state change.
func (p *StripePort) CaptureDeposit(ctx context.Context, req CaptureRequest) (CaptureResult, error) {
	if err := RejectPAN(req.PaymentRef, req.IdempotencyKey); err != nil {
		return CaptureResult{}, err
	}
	pi, err := p.retrievePI(ctx, req.PaymentRef)
	if err != nil {
		return CaptureResult{}, err
	}
	if err := checkMismatch(req.AmountMinor, req.Currency, pi); err != nil {
		return CaptureResult{}, err
	}
	if pi.Status == "canceled" {
		return CaptureResult{}, errors.New("payments: payment declined")
	}
	cparams := &stripe.PaymentIntentCaptureParams{
		AmountToCapture: stripe.Int64(req.AmountMinor),
	}
	cparams.Params = p.apiParams(req.IdempotencyKey)
	var captured *stripe.PaymentIntent
	err = p.policy.do(ctx, "capture", func(callCtx context.Context) error {
		cparams.Context = callCtx
		var e error
		captured, e = p.client.V1PaymentIntents.Capture(callCtx, req.PaymentRef, cparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return CaptureResult{}, ErrCircuitOpen
		}
		return CaptureResult{}, stripeCallError("capture payment intent", err)
	}
	status, err := mapProviderStatus(string(captured.Status))
	if err != nil {
		return CaptureResult{}, err
	}
	if status != "captured" {
		return CaptureResult{}, errors.New("payments: unexpected provider status at capture")
	}
	return CaptureResult{
		PaymentRef:  captured.ID,
		Status:      status,
		AmountMinor: captured.Amount,
		Currency:    string(captured.Currency),
	}, nil
}

// RefundPayment performs a full-amount refund. Replaying the same
// caller-minted Idempotency-Key returns the original refund object
// (Stripe idempotent replay), never a second refund.
func (p *StripePort) RefundPayment(ctx context.Context, req RefundRequest) (RefundResult, error) {
	if err := RejectPAN(req.PaymentRef, req.Reason, req.IdempotencyKey); err != nil {
		coreexit.LogCoreExit("payments.RefundPayment", coreexit.ReasonValidationFailed, coreexit.CauseInvalidRequest, coreexit.StatusError)
		return RefundResult{}, err
	}
	pi, err := p.retrievePI(ctx, req.PaymentRef)
	if err != nil {
		return RefundResult{}, err
	}
	if err := checkMismatch(req.AmountMinor, req.Currency, pi); err != nil {
		return RefundResult{}, err
	}
	if pi.Status != "succeeded" {
		return RefundResult{}, errors.New("payments: payment not refundable in current status")
	}
	rparams := &stripe.RefundCreateParams{
		PaymentIntent: stripe.String(req.PaymentRef),
		Amount:        stripe.Int64(req.AmountMinor),
	}
	if r := strings.TrimSpace(req.Reason); r != "" {
		rparams.Reason = stripe.String(r)
	}
	rparams.Params = p.apiParams(req.IdempotencyKey)
	var refund *stripe.Refund
	err = p.policy.do(ctx, "refund", func(callCtx context.Context) error {
		rparams.Context = callCtx
		var e error
		refund, e = p.client.V1Refunds.Create(callCtx, rparams)
		return e
	})
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) {
			return RefundResult{}, ErrCircuitOpen
		}
		return RefundResult{}, stripeCallError("create refund", err)
	}
	if refund.Status != "succeeded" {
		return RefundResult{}, errors.New("payments: refund not succeeded")
	}
	return RefundResult{
		RefundRef:   refund.ID,
		PaymentRef:  req.PaymentRef,
		Status:      "refunded",
		AmountMinor: refund.Amount,
		Currency:    string(refund.Currency),
	}, nil
}

// Status retrieves the PaymentIntent and maps the provider status
// through the closed vocabulary.
func (p *StripePort) Status(ctx context.Context, req StatusRequest) (StatusResult, error) {
	if err := RejectPAN(req.PaymentRef); err != nil {
		return StatusResult{}, err
	}
	pi, err := p.retrievePI(ctx, req.PaymentRef)
	if err != nil {
		return StatusResult{}, err
	}
	status, err := mapProviderStatus(string(pi.Status))
	if err != nil {
		return StatusResult{}, err
	}
	return StatusResult{
		PaymentRef:  pi.ID,
		Status:      status,
		AmountMinor: pi.Amount,
		Currency:    string(pi.Currency),
	}, nil
}

// stripeEventEnvelope is the minimal verified payload shape for the
// closed webhook mapping. Fields may be absent; the framed RawEvent
// envelope (ID, Type) remains authoritative for routing.
type stripeEventEnvelope struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID            string `json:"id"`
			PaymentIntent string `json:"payment_intent"`
			Status        string `json:"status"`
		} `json:"object"`
	} `json:"data"`
}

// verify enforces the per-instance HMAC-SHA256 scheme over
// "<unix-ts>.<payload>" with a ±300s skew bound (server clock). Any
// failure is a uniform refusal; no state is touched. Delegates to the
// exported VerifyStripeSignature primitive — one seam, never re-derived
// (TKT-316i F-DISPATCH-4).
func (p *StripePort) verify(evt RawEvent) error {
	if evt.Timestamp.IsZero() {
		return errors.New("payments: missing event timestamp")
	}
	return VerifyStripeSignature(evt.Payload, p.webhookSecret, evt.Timestamp.Unix(), evt.Signature)
}

// IngestWebhook verifies the signature first (no Stripe call, no state
// change on failure), then applies the closed event mapping. A
// redelivery of a seen event.id returns the original Transition
// verbatim; nothing else happens. Unknown event types yield
// ErrUnhandledWebhookEvent and no Transition.
func (p *StripePort) IngestWebhook(_ context.Context, evt RawEvent) (Transition, error) {
	if err := RejectPAN(evt.ID, evt.Type, string(evt.Payload)); err != nil {
		coreexit.LogCoreExit("payments.IngestWebhook", coreexit.ReasonValidationFailed, coreexit.CauseInvalidRequest, coreexit.StatusError)
		return Transition{}, err
	}
	if err := p.verify(evt); err != nil {
		return Transition{}, err
	}
	var se stripeEventEnvelope
	if err := json.Unmarshal(evt.Payload, &se); err != nil {
		return Transition{}, errors.New("payments: malformed webhook payload")
	}
	if se.ID != "" && evt.ID != "" && se.ID != evt.ID {
		return Transition{}, errors.New("payments: webhook event id mismatch")
	}
	if se.Type != "" && evt.Type != "" && se.Type != evt.Type {
		return Transition{}, errors.New("payments: webhook event type mismatch")
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if prev, ok := p.seen[evt.ID]; ok {
		return prev, nil
	}

	ref := strings.TrimSpace(se.Data.Object.PaymentIntent)
	if ref == "" {
		ref = strings.TrimSpace(se.Data.Object.ID)
	}
	if ref == "" {
		return Transition{}, errors.New("payments: webhook payload carries no payment reference")
	}
	var from, to string
	switch evt.Type {
	case "payment_intent.succeeded":
		from, to = "requires_capture", "captured"
	case "payment_intent.payment_failed":
		from, to = "requires_capture", "declined"
	case "charge.refunded":
		from, to = "captured", "refunded"
	default:
		return Transition{}, ErrUnhandledWebhookEvent
	}
	tr := Transition{PaymentRef: ref, FromStatus: from, ToStatus: to, At: p.clock.Now()}
	p.seen[evt.ID] = tr
	return tr, nil
}
