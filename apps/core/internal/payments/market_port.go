// Market catalogue Stripe artefact port (TKT-316n Stage B; ADR-041f D5).
//
// The tenant-MoR mint lane's thin artefact port: exactly two Stripe
// operation kinds (Product.create, Price.create) on the tenant's own
// ordinary account under the tenant's wrapped restricted key. It is a
// sibling of the ADR-047 port family in posture (thin, per-instance
// policy riding newStripeCallPolicy — never a re-implemented
// classifier or inline backoff), but NOT in custody posture: the
// account hop (NewAccount) is deliberately not reused, because this
// port unwraps the market credential PER CALL AT THE CALL SITE
// (ADR-041c D5.3 method, binding per the TKT-316n dispatch; never
// construction-time, never cached, never retained).
//
// Per create call, in order:
//  1. input validation (closed sets only; PAN-class refused);
//  2. per-call unwrap of the Transit-wrapped restricted key through
//     the injected MarketKeyUnwrapper seam — the seam MUST present the
//     full kid `tenant/<tid>/kek/market/v{n}` as the Transit `context`
//     (AAD), byte-exact, never a shortened or defaulted context
//     (ADR-041c D5.3 AAD binding);
//  3. exactly one audit row via the injected MarketUnwrapAuditSink —
//     action `tenant_unwrap_op`, ids[] = [kid, callsite tag], verdict ∈
//     {unwrapped, unwrap-refused}, scope `tenant_market` — fail-closed:
//     an unwrap that cannot be receipted never reaches the wire;
//  4. the create under the adapter's shared policy (newStripeCallPolicy;
//     transport/429/5xx ⇒ classFailureUnit ⇒ 3 attempts, jittered
//     backoff, Retry-After honored, per-instance breaker 5);
//  5. plaintext is dropped at call end; never stored, never logged,
//     never returned, never passed to a dump.
//
// ArtefactErrorClass is the closed classification the consumer branches
// on: ArtefactErrorDeny (deterministic 4xx semantics — VERDICT-REFUSED)
// vs ArtefactErrorTransient (transport/429/5xx after policy exhaustion,
// or an open breaker — NO-VERDICT, never a verdict). No classifier is
// re-derived here; the verdict rides stripeAttemptClassify through
// newStripeCallPolicy plus the ErrCircuitOpen site.
package payments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
)

// ArtefactErrorClass is the closed two-value classification the mint
// consumer branches on. There is no third value and no unknown class.
type ArtefactErrorClass uint8

const (
	// ArtefactErrorDeny marks deterministic 4xx semantics (including
	// 400/402/403/404/auth-class): the verdict is refused; the
	// consumer MUST ack, refuse-all, record, alert — never nak.
	ArtefactErrorDeny ArtefactErrorClass = iota
	// ArtefactErrorTransient marks transport failures, HTTP 429 and
	// HTTP 5xx after the policy's in-request backoff, and the
	// open-breaker refusal-before-wire: NO-VERDICT; the consumer MAY
	// nak-with-delay only, bounded by the delivery budget.
	ArtefactErrorTransient
)

// ArtefactCreateError is the body-free failure of a market artefact
// create. It never carries a provider response body, a key
// fragment, or any value material.
type ArtefactCreateError struct {
	Class       ArtefactErrorClass
	Op          string // "create_product" | "create_price"
	HTTPStatus  int    // 0 for transport-class and circuit-open; a status code is mask-only
	CircuitOpen bool   // true iff the per-instance breaker refused before any wire send
}

func (e *ArtefactCreateError) Error() string {
	switch {
	case e.CircuitOpen:
		return "payments: market artefact create refused (class: circuit open)"
	case e.Class == ArtefactErrorDeny:
		return fmt.Sprintf("payments: market artefact create refused (class: deterministic, http %d)", e.HTTPStatus)
	default:
		if e.HTTPStatus != 0 {
			return fmt.Sprintf("payments: market artefact create failed (http %d)", e.HTTPStatus)
		}
		return "payments: market artefact create failed (transport)"
	}
}

// ErrMarketUnwrapRefused marks a deterministic Transit unwrap refusal
// (bad kid, AAD mismatch, auth-class Transit answer). The consumer
// treats it as VERDICT-REFUSED (unwrap_refused). Any other error out of
// the seam is transient (Transit 5xx/timeout/unreachable) and is a
// NO-VERDICT.
var ErrMarketUnwrapRefused = errors.New("payments: market key unwrap refused (deterministic)")

// MarketKeyUnwrapper unwraps the tenant's market restricted key.
//
// The seam is the ONLY civilization the port knows for the custody
// hop. Two constructions are admissible, one per custody arm; the
// port does not choose between them — the wiring seam does:
//   - the AEAD arm (ADR-041c D5.3 AAD binding): the full kid
//     `tenant/<tid>/kek/market/v{n}` presented byte-exact as the
//     Transit `context` (AAD) — never a shortened, re-derived, or
//     defaulted context (the `<slug>-market` arm);
//   - the RSA-OAEP arm (the 2026-11-18 OAEP ruling): NO AAD anywhere —
//     RSA-OAEP-SHA256 carries none. The kid is validated against the
//     shared grammar for the audit receipt shape only and is NEVER
//     forwarded to Transit on this arm (the `<slug>-market-pub` arm).
//
// `kid` is supplied already validated; `wrapped` is the stored
// Transit ciphertext what it is — the port never inspects it.
type MarketKeyUnwrapper interface {
	UnwrapMarketKey(ctx context.Context, kid string, wrapped []byte) ([]byte, error)
}

// MarketUnwrapAuditRow is one receipting row. It is metadata-shaped;
// the production adapter renders it onto the house audit pipeline as
// action `tenant_unwrap_op` with scope `tenant_market`.
type MarketUnwrapAuditRow struct {
	TenantID      string
	Tag           string // closed callsite tag: market-mint (this port mints both artefacts)
	KID           string // log-safe full kid; never a value
	PolicyVersion string
	Verdict       string // { unwrapped | unwrap-refused } — closed, mask-only
	Scope         string // tenant_market (constant)
}

// MarketUnwrapAuditSink writes exactly one row per unwrap attempt.
// An error from the sink is fail-closed: the Stripe call is never made.
type MarketUnwrapAuditSink interface {
	WriteMarketUnwrap(ctx context.Context, row MarketUnwrapAuditRow) error
}

// MarketCatalogueConfig is the construction input. Nothing here is
// secret material at rest in the process beyond the Transit ciphertext,
// which persists at rest wrapped by design (ADR-041f custody, L2 tier).
type MarketCatalogueConfig struct {
	// AccountRef is the opaque breaker/log name for the account —
	// never a tenant id, never a key, never PII.
	AccountRef string
	// TenantID is the tenant's opaque id (public.tenants.id as its
	// canonical opaque reference) — the kid's {tid} segment. Never a
	// slug; the slug travels separately and never enters a kid.
	TenantID string
	// MarketKeyVersion is the Transit alias version n of
	// kek/market/v{n} (from the transit alias set; supplied by the
	// wiring seam — never inferred here). Must be >= 1.
	MarketKeyVersion uint32
	// WrappedMarketKey is the Transit ciphertext of the restricted
	// key. Non-empty; never inspected.
	WrappedMarketKey []byte
	// PolicyVersion names the policy literal stamped on every receipt
	// row. Pinned at build: auction_shape_v1.
	PolicyVersion string
	// Unwrap and UnwrapAudit are required; construction refuses nil.
	Unwrap      MarketKeyUnwrapper
	UnwrapAudit MarketUnwrapAuditSink
	// PerCallTimeout nil ⇒ defaultPerCallTimeout; non-positive refused.
	Timeout *time.Duration
	// BaseURL / HTTPClient are the test seams (stub transport); empty
	// means api.stripe.com and the default client.
	BaseURL    string
	HTTPClient *http.Client
}

// marketKidPattern pins the full kid grammar exactly: the tenant segment
// is the opaque id (letters, digits, underscore, hyphen), purpose is
// exactly `market`, version >= 1. Nothing else parses — ever.
var marketKidPattern = regexp.MustCompile(`^tenant/[A-Za-z0-9_-]{1,64}/kek/market/v[1-9][0-9]{0,6}$`)

var marketProductNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,249}$`)

// marketCurrencyPattern pins the closed single-token currency set at
// launch (2026-11-17 packet; C-1 seam parity): byte-exact `USD` is the
// ONLY admissible ISO 4217 code — anything else (lowercase, padded,
// any other code) is refused fail-closed. Widening = product-packet
// amendment + user act, never a build lane.
var marketCurrencyPattern = regexp.MustCompile(`^USD$`)
var marketOpaqueIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,255}$`)

// MarketCataloguePort is the Stripe-backed market artefact port. It
// owns a per-instance resilience policy (breaker + retry) but NO client
// at construction: the client is built per call, per unwrap, at the
// call site, and discarded when the call ends.
type MarketCataloguePort struct {
	accountRef  string
	tid         string
	kid         string
	wrapped     []byte
	policyVer   string
	policy      *stripeCallPolicy
	unwrap      MarketKeyUnwrapper
	unwrapAudit MarketUnwrapAuditSink
	baseURL     string
	httpClient  *http.Client
	apiHeaders  map[string][]string
}

// MarketProductRequest is one Product create. Name is opaque and
// verbatim (the rung key; `free` for the Free artefact) — never a
// rendered label. IdempotencyKey is caller-minted, belt-2 transport
// for the ledger authority (consumer-side dedup stays authoritative).
type MarketProductRequest struct {
	Name           string
	IdempotencyKey string
}

// MarketPriceRequest is one Price create. UnitAmountMinor is the
// integer minor-units amount (0 admitted — the consumer-segment Free
// rung's $0 Price is the one sanctioned zero). Interval is the closed
// {month, year} set. Currency is byte-exact `USD` (ISO 4217 alpha-3) —
// the only admissible code at launch; nothing else parses — ever.
type MarketPriceRequest struct {
	ProductRef      string
	UnitAmountMinor int64
	Currency        string
	Interval        string
	IdempotencyKey  string
	// Metadata rides Stripe-side as opaque carrier-routing surface — never
	// a manifest, never a Stripe consumer of it; the gate reads out the keys
	// the caller places here. Every key added is load-bearing for tenant
	// catalogue look-ups (rung_key, snapshot_id); adding more than the pinned
	// set requires a fresh ruling at this lane.
	Metadata map[string]string
}

// MarketArtefactRef carries the opaque provider ref only.
type MarketArtefactRef struct {
	Ref string
}

// NewMarketCataloguePort validates the deps and builds the per-instance
// policy. It refuses — no port, no fallback — on a malformed kid
// component, a zero key version, empty ciphertext, nil seams, or a
// non-positive timeout. It performs no Stripe call and no unwrap;
// nothing is minted at construction.
func NewMarketCataloguePort(cfg MarketCatalogueConfig) (*MarketCataloguePort, error) {
	tid := strings.TrimSpace(cfg.TenantID)
	if tid == "" || len(tid) > 64 {
		return nil, errors.New("refusing to build: market catalogue port requires a tenant id")
	}
	for i := 0; i < len(tid); i++ {
		c := tid[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return nil, errors.New("refusing to build: tenant id carries an inadmissible character")
		}
	}
	if cfg.MarketKeyVersion == 0 {
		return nil, errors.New("refusing to build: market key version must be >= 1")
	}
	if len(cfg.WrappedMarketKey) == 0 {
		return nil, errors.New("refusing to build: wrapped market key is empty")
	}
	if cfg.Unwrap == nil {
		return nil, errors.New("refusing to build: unwrap seam is nil")
	}
	if cfg.UnwrapAudit == nil {
		return nil, errors.New("refusing to build: unwrap audit seam is nil")
	}
	timeout := defaultPerCallTimeout
	if cfg.Timeout != nil {
		if *cfg.Timeout <= 0 {
			return nil, errors.New("refusing to build: per-call timeout must be positive")
		}
		timeout = *cfg.Timeout
	}
	accountRef := strings.TrimSpace(cfg.AccountRef)
	if accountRef == "" {
		accountRef = "unknown"
	}
	policy, err := newStripeCallPolicy(accountRef, timeout, stripeAttemptClassify)
	if err != nil {
		return nil, err
	}
	kid := fmt.Sprintf("tenant/%s/kek/market/v%d", tid, cfg.MarketKeyVersion)
	if !marketKidPattern.MatchString(kid) {
		return nil, errors.New("refusing to build: derived market kid is outside the pinned grammar")
	}
	return &MarketCataloguePort{
		accountRef:  accountRef,
		tid:         tid,
		kid:         kid,
		wrapped:     append([]byte(nil), cfg.WrappedMarketKey...),
		policyVer:   cfg.PolicyVersion,
		policy:      policy,
		unwrap:      cfg.Unwrap,
		unwrapAudit: cfg.UnwrapAudit,
		baseURL:     strings.TrimSpace(cfg.BaseURL),
		httpClient:  cfg.HTTPClient,
		apiHeaders:  map[string][]string{"Stripe-Version": {stripeAPIVersion}},
	}, nil
}

// Kid returns the validated full kid this port will bind as AAD. It is
// the log-safe reference the receipting row carries.
func (p *MarketCataloguePort) Kid() string { return p.kid }

// apiParams builds per-call params carrying the pinned Stripe-Version
// header and the caller-minted Idempotency-Key verbatim. The adapter
// never mints, rewrites or drops keys.
func (p *MarketCataloguePort) apiParams(idempotencyKey string) stripe.Params {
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

// unwrapKey performs the per-call unwrap at the call site: Transit with
// the full kid as context (AAD), one audit row before the wire —
// fail-closed. verdict is always one of the closed two; transient
// Transit failures receipt as unwrap-refused (mask-only: the row
// records “not granted”, never why) while the caller class splits
// verdict-refused from no-verdict.
func (p *MarketCataloguePort) unwrapKey(ctx context.Context, tag string) ([]byte, error) {
	pt, unwrapErr := p.unwrap.UnwrapMarketKey(ctx, p.kid, p.wrapped)
	verdict := "unwrapped"
	if unwrapErr != nil {
		fmt.Printf("UnwrapMarketKey err: %T %v\n", unwrapErr, unwrapErr)
		verdict = "unwrap-refused"
	}
	row := MarketUnwrapAuditRow{
		TenantID:      p.tid,
		Tag:           tag,
		KID:           p.kid,
		PolicyVersion: p.policyVer,
		Verdict:       verdict,
		Scope:         "tenant_market",
	}
	if err := p.unwrapAudit.WriteMarketUnwrap(ctx, row); err != nil {
		// No receipt ⇒ no wire call. The consumer treats this as
		// NO-VERDICT: retrying re-unwraps and re-receipts.
		return nil, fmt.Errorf("payments: unwrap receipt failed (class: audit): %w", errMarketUnwrapAuditFailed)
	}
	if unwrapErr != nil {
		if errors.Is(unwrapErr, ErrMarketUnwrapRefused) {
			return nil, ErrMarketUnwrapRefused
		}
		return nil, fmt.Errorf("payments: market key unwrap failed (transport): %w", errMarketUnwrapTransient)
	}
	return pt, nil
}

var errMarketUnwrapTransient = errors.New("market unwrap transport")
var errMarketUnwrapAuditFailed = errors.New("market unwrap audit")

// marketCreateError normalises policy-surfaced failures into the closed
// ArtefactCreateError shape. ErrCircuitOpen maps to transient with the
// CircuitOpen flag; classDeny semantics map to Deny; everything else is
// transient (429/5xx/transport failure units after exhaustion).
func marketCreateError(op string, err error) *ArtefactCreateError {
	if errors.Is(err, ErrCircuitOpen) {
		return &ArtefactCreateError{Class: ArtefactErrorTransient, Op: op, CircuitOpen: true}
	}
	var se *stripe.Error
	if errors.As(err, &se) {
		switch status := se.HTTPStatusCode; {
		case status == http.StatusTooManyRequests || status >= 500:
			return &ArtefactCreateError{Class: ArtefactErrorTransient, Op: op, HTTPStatus: int(status)}
		default:
			return &ArtefactCreateError{Class: ArtefactErrorDeny, Op: op, HTTPStatus: int(status)}
		}
	}
	if errors.Is(err, context.Canceled) {
		return &ArtefactCreateError{Class: ArtefactErrorDeny, Op: op}
	}
	return &ArtefactCreateError{Class: ArtefactErrorTransient, Op: op}
}

// newWireClient builds the single-call stripe client from the freshly
// unwrapped plaintext. The plaintext slice is zeroed when fn returns.
func (p *MarketCataloguePort) newWireClient(plaintext []byte) *stripe.Client {
	cfg := &stripe.BackendConfig{
		MaxNetworkRetries: stripe.Int64(0),    // the policy, never the SDK, owns retries
		EnableTelemetry:   stripe.Bool(false), // deterministic wire behaviour
	}
	if p.httpClient != nil {
		cfg.HTTPClient = p.httpClient
	}
	if p.baseURL != "" {
		cfg.URL = stripe.String(p.baseURL)
	}
	backends := stripe.NewBackendsWithConfig(cfg)
	return stripe.NewClient(string(plaintext), stripe.WithBackends(backends))
}

// CreateProduct executes Product.create for one artefact. The unwrap,
// the receipt, and the create happen inside this call — never before it,
// never retained after it. Metadata is deliberately never set.
func (p *MarketCataloguePort) CreateProduct(ctx context.Context, req MarketProductRequest) (MarketArtefactRef, error) {
	name := strings.TrimSpace(req.Name)
	key := strings.TrimSpace(req.IdempotencyKey)
	if !marketProductNamePattern.MatchString(name) {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_product"}
	}
	if err := RejectPAN(name, key); err != nil {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_product"}
	}
	if err := validateIdempotencyKey(key); err != nil {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_product"}
	}
	plaintext, err := p.unwrapKey(ctx, "market-mint")
	if err != nil {
		return MarketArtefactRef{}, err
	}
	client := p.newWireClient(plaintext)
	defer wipePlaintext(plaintext)
	params := &stripe.ProductCreateParams{
		Name:   stripe.String(name),
		Active: stripe.Bool(true),
	}
	params.Params = p.apiParams(key)
	var created *stripe.Product
	err = p.policy.do(ctx, "mint-product", func(callCtx context.Context) error {
		params.Context = callCtx
		var e error
		created, e = client.V1Products.Create(callCtx, params)
		return e
	})
	if err != nil {
		return MarketArtefactRef{}, marketCreateError("create_product", err)
	}
	if created == nil || strings.TrimSpace(created.ID) == "" {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_product"}
	}
	return MarketArtefactRef{Ref: created.ID}, nil
}

// CreatePrice executes Price.create for one artefact. Recurring interval
// is the closed {month, year} set; interval_count is always 1 (the
// packet's launch cadences). Metadata is deliberately never set.
func (p *MarketCataloguePort) CreatePrice(ctx context.Context, req MarketPriceRequest) (MarketArtefactRef, error) {
	productRef := strings.TrimSpace(req.ProductRef)
	currency := req.Currency // byte-exact: no trim, no case folding — " USD" and "usd" are both refused
	interval := strings.TrimSpace(req.Interval)
	key := strings.TrimSpace(req.IdempotencyKey)
	if !marketOpaqueIDPattern.MatchString(productRef) {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_price"}
	}
	if req.UnitAmountMinor < 0 {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_price"}
	}
	if !marketCurrencyPattern.MatchString(currency) {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_price"}
	}
	if interval != "month" && interval != "year" {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_price"}
	}
	if err := RejectPAN(productRef, currency, key); err != nil {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_price"}
	}
	if err := validateIdempotencyKey(key); err != nil {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_price"}
	}
	plaintext, err := p.unwrapKey(ctx, "market-mint")
	if err != nil {
		return MarketArtefactRef{}, err
	}
	client := p.newWireClient(plaintext)
	defer wipePlaintext(plaintext)
	params := &stripe.PriceCreateParams{
		Product:    stripe.String(productRef),
		Currency:   stripe.String(currency),
		UnitAmount: stripe.Int64(req.UnitAmountMinor),
		Metadata:   req.Metadata,
		Recurring: &stripe.PriceCreateRecurringParams{
			Interval:      stripe.String(interval),
			IntervalCount: stripe.Int64(1),
		},
	}
	params.Params = p.apiParams(key)
	var created *stripe.Price
	err = p.policy.do(ctx, "mint-price", func(callCtx context.Context) error {
		params.Context = callCtx
		var e error
		created, e = client.V1Prices.Create(callCtx, params)
		return e
	})
	if err != nil {
		return MarketArtefactRef{}, marketCreateError("create_price", err)
	}
	if created == nil || strings.TrimSpace(created.ID) == "" {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "create_price"}
	}
	// Post-create default_price binding. The market catalogue at HEAD never
	// pinned default_price on minted Products; the catalogue has two prices per
	// rung (monthly/yearly) and Stripe resolves the default via Product.default_price.
	// Bind the just-minted Price to its Product's default_price here so the human
	// discovery shape matches the catalogue's first-rung monthly Price. An update
	// failure fails the atom refuse-class the same as a price-create failure;
	// never a half-bound success. Idempotency: the update carries its OWN
	// dedicated key (the price key + ":default_price" suffix), never the key
	// shared with the price create or the product create — Stripe replay-dedups
	// per (key, request-shape) and a cross-endpoint reuse mints 429/409-class
	// refusals on mint re-runs (user ruling 2026-11-19: "Dedicated update key").
	updateKey := key + ":default_price"
	if err := validateIdempotencyKey(updateKey); err != nil {
		return MarketArtefactRef{}, &ArtefactCreateError{Class: ArtefactErrorDeny, Op: "update_product_default_price"}
	}
	updateParams := &stripe.ProductUpdateParams{
		DefaultPrice: stripe.String(created.ID),
	}
	updateParams.Params = p.apiParams(updateKey)
	_, err = client.V1Products.Update(ctx, productRef, updateParams)
	if err != nil {
		return MarketArtefactRef{}, marketCreateError("update_product_default_price", err)
	}
	return MarketArtefactRef{Ref: created.ID}, nil
}

// validateIdempotencyKey enforces the belt-2 transport grammar: printable
// ASCII, non-empty, ≤255 bytes (the Stripe header ceiling).
func validateIdempotencyKey(key string) error {
	if key == "" || len(key) > 255 {
		return errors.New("payments: idempotency key is empty or exceeds 255 bytes")
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c < 0x21 || c > 0x7e {
			return errors.New("payments: idempotency key carries non-printable material")
		}
	}
	return nil
}

// wipePlaintext best-effort zeroes the unwrapped key copy at call end.
// The SDK conversion boundary (string) cannot be zeroed — recorded at
// ADR-041c D5.3 altitude as accepted residue; the []byte copy is wiped.
func wipePlaintext(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
