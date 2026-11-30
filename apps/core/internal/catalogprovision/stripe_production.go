package catalogprovision

import (
	"context"
	"errors"
	"strings"

	stripe "github.com/stripe/stripe-go/v87"
)

// stripeVersionPinned mirrors the payments-lane pin (payments.stripeAPIVersion,
// TKT-316g 2026-11-15): the SDK default is never relied on. The two
// literals must move together.
const stripeVersionPinned = "2026-10-28.endive"

// StripeCatalogClient is the production binding over stripe-go. It is
// constructed inside the deploy-time process only, never at boot,
// never per request, never in tests. Unit tests use the in-package
// fake; no suite in this repository constructs this type.
type StripeCatalogClient struct {
	client *stripe.Client
}

// validateStripeKey refuses empty/whitespace and ciphertext-at-the-
// plaintext-seam keys — never a value in the error.
func validateStripeKey(apiKey string) error {
	k := strings.TrimSpace(apiKey)
	if k == "" {
		return errors.New("catalog provision: custody unavailable (class: credentials)")
	}
	if strings.HasPrefix(k, "vault:") {
		return errors.New("catalog provision: construction refused (class: ciphertext_at_plaintext_seam)")
	}
	return nil
}

// NewStripeCatalogClient builds the production client inside the
// custody construction frame. An empty or placeholder key is refused.
// The plaintext key is handed to the SDK and never logged, returned,
// audited, or printed.
func NewStripeCatalogClient(apiKey string) (*StripeCatalogClient, error) {
	if err := validateStripeKey(apiKey); err != nil {
		return nil, err
	}
	cfg := &stripe.BackendConfig{
		MaxNetworkRetries: stripe.Int64(0),    // no SDK-side retries; the engine is one-shot and fail-closed
		EnableTelemetry:   stripe.Bool(false), // deterministic wire behaviour
	}
	backends := stripe.NewBackendsWithConfig(cfg)
	return &StripeCatalogClient{client: stripe.NewClient(strings.TrimSpace(apiKey), stripe.WithBackends(backends))}, nil
}

func (c *StripeCatalogClient) apiParams() stripe.Params {
	return stripe.Params{Headers: map[string][]string{"Stripe-Version": {stripeVersionPinned}}}
}

func (c *StripeCatalogClient) productToObject(p *stripe.Product) ProductObject {
	return ProductObject{
		Type:     string(p.Object),
		ID:       p.ID,
		Livemode: p.Livemode,
		Active:   p.Active,
		Metadata: map[string]string(p.Metadata),
	}
}

func (c *StripeCatalogClient) priceToObject(p *stripe.Price) PriceObject {
	productRef := ""
	if p.Product != nil {
		productRef = p.Product.ID
	}
	interval := ""
	intervalCount := 0
	if p.Recurring != nil {
		interval = string(p.Recurring.Interval)
		intervalCount = int(p.Recurring.IntervalCount)
	}
	return PriceObject{
		Type:          string(p.Object),
		ID:            p.ID,
		ProductRef:    productRef,
		Livemode:      p.Livemode,
		Active:        p.Active,
		Currency:      string(p.Currency),
		UnitAmount:    p.UnitAmount,
		Interval:      interval,
		IntervalCount: intervalCount,
		LookupKey:     p.LookupKey,
		Metadata:      map[string]string(p.Metadata),
	}
}

// FindProductByHandle: search over the metadata marker; Limit bounds
// the page; more than one hit is reported to the caller, never
// silently narrowed.
func (c *StripeCatalogClient) FindProductByHandle(ctx context.Context, handle string) ([]ProductObject, error) {
	params := &stripe.ProductSearchParams{
		SearchParams: stripe.SearchParams{
			Query:   "metadata['catalog_handle']:'" + handle + "' AND active:'true'",
			Limit:   stripe.Int64(5),
			Single:  true,
			Context: ctx,
		},
	}
	list := c.client.V1Products.Search(ctx, params)
	if list.Err() != nil {
		return nil, list.Err()
	}
	out := make([]ProductObject, 0, len(list.Data()))
	for _, p := range list.Data() {
		if p != nil {
			out = append(out, c.productToObject(p))
		}
	}
	return out, nil
}

// FindPriceByLookupKey: the indexed lookup-key surface; zero to five
// hits.
func (c *StripeCatalogClient) FindPriceByLookupKey(ctx context.Context, lookupKey string) ([]PriceObject, error) {
	active := true
	params := &stripe.PriceListParams{
		ListParams: stripe.ListParams{Context: ctx},
		LookupKeys: []*string{&lookupKey},
		Active:     &active,
	}
	params.Limit = stripe.Int64(5)
	list := c.client.V1Prices.List(ctx, params)
	out := make([]PriceObject, 0, 5)
	for _, p := range list.Data() {
		if p != nil {
			out = append(out, c.priceToObject(p))
		}
	}
	if list.Err() != nil {
		return nil, list.Err()
	}
	return out, nil
}

func (c *StripeCatalogClient) GetProduct(ctx context.Context, id string) (*ProductObject, error) {
	params := &stripe.ProductRetrieveParams{Params: c.apiParams()}
	params.Context = ctx
	p, err := c.client.V1Products.Retrieve(ctx, id, params)
	if err != nil {
		return nil, err
	}
	out := c.productToObject(p)
	return &out, nil
}

func (c *StripeCatalogClient) GetPrice(ctx context.Context, id string) (*PriceObject, error) {
	params := &stripe.PriceRetrieveParams{Params: c.apiParams()}
	params.Context = ctx
	p, err := c.client.V1Prices.Retrieve(ctx, id, params)
	if err != nil {
		return nil, err
	}
	out := c.priceToObject(p)
	return &out, nil
}

func (c *StripeCatalogClient) ListActiveProducts(ctx context.Context) ([]ProductObject, error) {
	active := true
	params := &stripe.ProductListParams{
		ListParams: stripe.ListParams{Context: ctx},
		Active:     &active,
	}
	params.Limit = stripe.Int64(100)
	list := c.client.V1Products.List(ctx, params)
	out := make([]ProductObject, 0, 16)
	for _, p := range list.Data() {
		if p != nil {
			out = append(out, c.productToObject(p))
		}
	}
	if list.Err() != nil {
		return nil, list.Err()
	}
	return out, nil
}

func (c *StripeCatalogClient) ListActivePrices(ctx context.Context) ([]PriceObject, error) {
	active := true
	params := &stripe.PriceListParams{
		ListParams: stripe.ListParams{Context: ctx},
		Active:     &active,
	}
	params.Limit = stripe.Int64(100)
	list := c.client.V1Prices.List(ctx, params)
	out := make([]PriceObject, 0, 16)
	for _, p := range list.Data() {
		if p != nil {
			out = append(out, c.priceToObject(p))
		}
	}
	if list.Err() != nil {
		return nil, list.Err()
	}
	return out, nil
}

func (c *StripeCatalogClient) CreateProduct(ctx context.Context, params CreateProductParams) (*ProductObject, error) {
	p := &stripe.ProductCreateParams{Params: c.apiParams()}
	p.Context = ctx
	p.Name = stripe.String(params.Name)
	p.Active = stripe.Bool(params.Active)
	p.Metadata = params.Metadata
	created, err := c.client.V1Products.Create(ctx, p)
	if err != nil {
		return nil, err
	}
	out := c.productToObject(created)
	return &out, nil
}

func (c *StripeCatalogClient) CreatePrice(ctx context.Context, params CreatePriceParams) (*PriceObject, error) {
	p := &stripe.PriceCreateParams{Params: c.apiParams()}
	p.Context = ctx
	p.Product = stripe.String(params.ProductRef)
	p.LookupKey = stripe.String(params.LookupKey)
	p.Currency = stripe.String(params.Currency)
	p.UnitAmount = stripe.Int64(params.UnitAmount)
	p.Recurring = &stripe.PriceCreateRecurringParams{
		Interval:      stripe.String(params.Interval),
		IntervalCount: stripe.Int64(int64(params.IntervalCount)),
	}
	p.Metadata = params.Metadata
	created, err := c.client.V1Prices.Create(ctx, p)
	if err != nil {
		return nil, err
	}
	out := c.priceToObject(created)
	return &out, nil
}
