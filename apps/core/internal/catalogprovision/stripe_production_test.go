package catalogprovision

import (
	"strings"
	"testing"

	stripe "github.com/stripe/stripe-go/v87"
)

// Production-binding unit tests — mapping and constructor logic only.
// No suite ever dials out; the network methods stay untested by design.

func TestValidateStripeKeyRefusals(t *testing.T) {
	if err := validateStripeKey(""); err == nil {
		t.Fatal("empty key accepted")
	}
	if err := validateStripeKey("   "); err == nil {
		t.Fatal("whitespace key accepted")
	}
	if err := validateStripeKey("vault:ciphertext"); err == nil {
		t.Fatal("ciphertext accepted at the plaintext seam")
	}
	// validStripeKey accepts a well-formed opaque key shape
	if err := validateStripeKey("testsecret-production-bind-never-a-real-key-0001"); err != nil {
		t.Fatalf("valid key refused: %v", err)
	}
	// The constructor itself builds the SDK client and its default
	// HTTP transport; the suite never calls it (AC1 guard).
}

func TestAPIParamsPinsStripeVersion(t *testing.T) {
	c := &StripeCatalogClient{}
	p := c.apiParams()
	if got := p.Headers["Stripe-Version"]; len(got) != 1 || got[0] != stripeVersionPinned {
		t.Fatalf("Stripe-Version header = %v, want [%s]", got, stripeVersionPinned)
	}
}

func TestPriceToObjectMapping(t *testing.T) {
	productRef := &stripe.Product{ID: "prod_map_1", Object: "product"}
	p := &stripe.Price{
		ID:         "price_map_1",
		Object:     "price",
		Active:     true,
		Livemode:   true,
		Currency:   stripe.Currency("usd"),
		UnitAmount: 150000,
		LookupKey:  "catalog_price_enterprise-monthly",
		Product:    productRef,
		Recurring:  &stripe.PriceRecurring{Interval: stripe.PriceRecurringInterval("month"), IntervalCount: 1},
		Metadata:   map[string]string{MetadataPlanKey: "enterprise-monthly", MetadataCatalogHandle: "catalog_price_enterprise-monthly"},
	}
	c := &StripeCatalogClient{}
	o := c.priceToObject(p)
	if o.Type != "price" || o.ID != "price_map_1" || !o.Livemode || !o.Active {
		t.Fatalf("identity cells wrong: %+v", o)
	}
	if o.ProductRef != "prod_map_1" || o.Currency != "usd" || o.UnitAmount != 150000 {
		t.Fatalf("binding cells wrong: %+v", o)
	}
	if o.Interval != "month" || o.IntervalCount != 1 || o.LookupKey != "catalog_price_enterprise-monthly" {
		t.Fatalf("cadence/handle cells wrong: %+v", o)
	}
	if o.Metadata[MetadataPlanKey] != "enterprise-monthly" {
		t.Fatalf("metadata cell wrong: %+v", o.Metadata)
	}
}

func TestProductToObjectMapping(t *testing.T) {
	p := &stripe.Product{
		ID:       "prod_map_2",
		Object:   "product",
		Active:   true,
		Livemode: false,
		Metadata: map[string]string{MetadataCatalogHandle: "catalog_product_pro"},
	}
	c := &StripeCatalogClient{}
	o := c.productToObject(p)
	if o.Type != "product" || o.ID != "prod_map_2" || o.Livemode || !o.Active {
		t.Fatalf("identity cells wrong: %+v", o)
	}
	if o.Metadata[MetadataCatalogHandle] != "catalog_product_pro" {
		t.Fatalf("handle cell wrong: %+v", o.Metadata)
	}
}

func TestProductDigestDeterministic(t *testing.T) {
	p1 := &ProductObject{Type: KindProduct, ID: "prod_x", Livemode: false, Active: true, Metadata: map[string]string{MetadataCatalogHandle: "catalog_product_pro"}}
	if productDigest(p1) != productDigest(p1) {
		t.Fatal("product digest not deterministic")
	}
	if len(productDigest(p1)) != 64 {
		t.Fatal("product digest not sha256-hex")
	}
}

func TestClassErrorRoundTrip(t *testing.T) {
	err := classError{ClassPlansSourceUnbound}
	if got := ClassOf(err); got != ClassPlansSourceUnbound {
		t.Fatalf("ClassOf = %q want %q", got, ClassPlansSourceUnbound)
	}
	if !strings.Contains(err.Error(), ClassPlansSourceUnbound) {
		t.Fatal("classError message does not name the class")
	}
	if ClassOf(nil) != ClassUndecidable {
		t.Fatal("nil error must map to the undecidable class")
	}
}

func TestRandomTraceIDShape(t *testing.T) {
	id := randomTraceID()
	if !strings.HasPrefix(id, "trace_") || len(id) != len("trace_")+32 {
		t.Fatalf("trace id shape wrong: %q", id)
	}
	if randomTraceID() == randomTraceID() {
		t.Fatal("trace ids not random")
	}
}
