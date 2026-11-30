package catalogprovision

import "context"

// ProductObject and PriceObject are the read-back shapes the engine
// verifies. RequestID/LastResponse are provider-added noise carried
// structurally to prove the digest ignores them (they never enter the
// canonical projection).
type ProductObject struct {
	Type         string // "product"; verified — a wrong kind is a failed provision
	ID           string
	Livemode     bool
	Active       bool
	Metadata     map[string]string
	RequestID    string
	LastResponse string
}

type PriceObject struct {
	Type          string // "price"; verified — a wrong kind is a failed provision
	ID            string
	ProductRef    string
	Livemode      bool
	Active        bool
	Currency      string
	UnitAmount    int64
	Interval      string
	IntervalCount int
	LookupKey     string
	Metadata      map[string]string
	RequestID     string
	LastResponse  string
}

// CreateProductParams / CreatePriceParams carry exactly the pinned
// desired-state cells — never anything else.
type CreateProductParams struct {
	Name     string
	Metadata map[string]string
	Active   bool
}

type CreatePriceParams struct {
	ProductRef    string
	LookupKey     string
	Currency      string
	UnitAmount    int64
	Interval      string
	IntervalCount int
	Metadata      map[string]string
}

// ReadOnlyCatalogClient is the compile-time read-only surface. The
// reconciler consumes exactly this interface — no write method is
// reachable or constructible through it.
type ReadOnlyCatalogClient interface {
	// FindProductByHandle returns every Product matching the stable
	// metadata handle (zero, one, or many — the caller fails closed on
	// duplicates).
	FindProductByHandle(ctx context.Context, handle string) ([]ProductObject, error)
	// FindPriceByLookupKey returns every Price carrying the stable
	// lookup_key (zero, one, or many).
	FindPriceByLookupKey(ctx context.Context, lookupKey string) ([]PriceObject, error)
	GetProduct(ctx context.Context, id string) (*ProductObject, error)
	GetPrice(ctx context.Context, id string) (*PriceObject, error)
	ListActiveProducts(ctx context.Context) ([]ProductObject, error)
	ListActivePrices(ctx context.Context) ([]PriceObject, error)
}

// CatalogStripeClient is the provisioner-only surface: the read-only
// interface plus exactly two create calls. Nothing else — no update,
// no archive, no delete, no re-point exists anywhere in this package.
type CatalogStripeClient interface {
	ReadOnlyCatalogClient
	CreateProduct(ctx context.Context, params CreateProductParams) (*ProductObject, error)
	CreatePrice(ctx context.Context, params CreatePriceParams) (*PriceObject, error)
}
