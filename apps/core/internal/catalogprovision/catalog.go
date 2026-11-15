// Package catalogprovision implements the deploy-time, one-shot SaaS
// catalogue provisioner and its read-only reconciler (TKT-365c;
// ADR-012d D2/D3/D5/D9/D10 as extended by ADR-012e D2/D3/D5/§Carrier
// pins/§Ratified pin; custody per ADR-047 D9/D2 and TKT-316g's ruled
// venue, consumed verbatim).
//
// The one-shot provisioner is the ONLY writer of platform SaaS Stripe
// artefacts in the catalogue lane. It runs pre-serve, once per deploy,
// sequentially, in plan-key order, with lookup-before-create by the
// pinned stable handle and verify-after-create against a versioned
// canonical-projection digest (stripe-catalog-digest-v1). The expected
// set is closed by enumeration: exactly the four sellable artefacts
// (pro, scale, enterprise-monthly, enterprise-annual) under the Pro,
// Scale and Enterprise Products; the Enterprise Product row is ensured
// exactly once and is not itself sellable.
//
// The reconciler is read-only: it looks the artefacts up by the stable
// handle, re-reads, recomputes the digest, compares against the
// manifest, and writes verdict-only rows with a TTL — never a Stripe
// write, never an auto-repair.
//
// Failure discipline is fail-closed everywhere: a mismatch, duplicate,
// absence, or undecidable state stops the build, fails the deploy,
// leaves every price_present row false, and emits a mask-only audit row
// naming the class only. There is no best-effort path.
//
// Mask-only audit discipline (ADR-012d D10): rows carry tuples of the
// class (tenant_id=n/a=platform, plan_key-or-unresolved, verdict,
// drift-class) plus trace identity — never amounts, Price ids, Product
// ids, keys, whsec material, or card material.
package catalogprovision

// DigestVersion is the canonical-projection digest token pinned by this
// build (not-decided row 1 disposition: stripe-catalog-digest-v1).
const DigestVersion = "stripe-catalog-digest-v1"

// Artefact kinds. Product and Price are the only kinds that exist.
const (
	KindProduct = "product"
	KindPrice   = "price"
)

// The closed enum of sellable plan keys (ADR-012a D2/D-7; product
// R-number ruling bb1527544; ADR-012e D1/D2). Exactly four keys; the
// bare "enterprise" key is never admitted; Pro/Scale are monthly-only
// forever; no third cadence token exists.
const (
	PlanKeyPro               = "pro"
	PlanKeyScale             = "scale"
	PlanKeyEnterpriseMonthly = "enterprise-monthly"
	PlanKeyEnterpriseAnnual  = "enterprise-annual"
)

// planKeyOrder is the pinned processing order — the ticket's
// enumeration order, also the order manifests and flips land in.
var planKeyOrder = []string{PlanKeyPro, PlanKeyScale, PlanKeyEnterpriseMonthly, PlanKeyEnterpriseAnnual}

// orderedPlanKeys returns the closed enum in pinned processing order.
func orderedPlanKeys() []string {
	out := make([]string, len(planKeyOrder))
	copy(out, planKeyOrder)
	return out
}

// isClosedEnumKey reports whether key is exactly one of the four closed
// enum values (byte-equal, no normalisation).
func isClosedEnumKey(key string) bool {
	switch key {
	case PlanKeyPro, PlanKeyScale, PlanKeyEnterpriseMonthly, PlanKeyEnterpriseAnnual:
		return true
	default:
		return false
	}
}

// ArtefactExpectation is the pinned expectation struct (ADR-012d D3).
// Livemode is pinned per construction mode: prod-class construction
// expects Livemode=true; dev construction expects false.
type ArtefactExpectation struct {
	PlanKey         string
	Kind            string // KindProduct | KindPrice
	Interval        string // "" for a Product; "month"|"year" for a Price
	IntervalCount   int    // 0 for a Product; exactly 1 for a Price
	Currency        string // "" for a Product; exactly "usd" for a Price
	UnitAmount      int64  // 0 for a Product; minor units > 0 for a Price
	ProductRef      string // owning Product's id for a Price; "" for a Product
	MetadataPlanKey string // row key for a sellable Price; "" for Products
	StableHandle    string // catalog_* handle for lookup-before-create
	Livemode        bool
}

// CanonicalProjection is the digest's input surface (ADR-012d D3;
// ADR-012e D2/D3). It is computed ONLY over controlled invariants —
// never raw provider JSON, never LastResponse, never anything the
// provider added.
type CanonicalProjection struct {
	StrVersion      string
	Kind            string
	ObjectID        string
	Livemode        bool
	Active          bool
	ProductRef      string
	Interval        string
	IntervalCount   int
	Currency        string
	UnitAmount      int64
	MetadataPlanKey string
	StableHandle    string
}

// Stable handles (not-decided row 2 disposition). One class uniformly:
// the Stripe metadata marker catalog_handle on all five artefact
// objects, plus Stripe-native lookup_key on the four Prices carrying
// the same handle string. Products carry no lookup_key (Stripe does not
// support one); the marker is their lookup surface.
const (
	HandleProductPro             = "catalog_product_pro"
	HandleProductScale           = "catalog_product_scale"
	HandleProductEnterprise      = "catalog_product_enterprise"
	HandlePricePro               = "catalog_price_pro"
	HandlePriceScale             = "catalog_price_scale"
	HandlePriceEnterpriseMonthly = "catalog_price_enterprise-monthly"
	HandlePriceEnterpriseAnnual  = "catalog_price_enterprise-annual"
)

// MetadataCatalogHandle is the metadata key carrying the stable handle
// on every catalogue Product and Price. The handle is a lookup handle
// only — never a second plan identity, never an admission input.
const MetadataCatalogHandle = "catalog_handle"

// MetadataPlanKey is the Stripe Price metadata key binding a Price
// 1:1 to a public.plans row (ADR-012a D5; ADR-012d D2 as extended).
const MetadataPlanKey = "plan_key"
