package catalogprovision

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

var ctx = context.Background()

// ---------------------------------------------------------------------
// AC1 — construction guard: the suite never constructs a real
// transport; the fake is the only Stripe reachable. Any test running
// with the live-venue env affirmed fails fast.
// ---------------------------------------------------------------------
func TestConstructionGuard(t *testing.T) {
	// The guard is structural: StripeCatalogClient is never constructed
	// in this suite; the fake has no socket, no transport, no credentials.
	if got := strings.TrimSpace(os.Getenv("CSPRNG_TEST_ALLOW_LIVE_STRIPE")); got != "" {
		t.Fatalf("refusing to run: CSPRNG_TEST_ALLOW_LIVE_STRIPE is set; the suite is hermetic and never dials Stripe")
	}
	f := newFixture(false)
	if _, ok := any(f.fake).(CatalogStripeClient); !ok {
		t.Fatal("fake must satisfy CatalogStripeClient")
	}
	// Hard bar: no test file in this package may construct the
	// production client (source scan — a t.Fatal, never a skip).
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, "_test.go") {
			continue
		}
		if name == "catalogprovision_test.go" {
			continue // this file carries the guard itself
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(b), "NewStripeCatalogClient(") {
			t.Fatalf("test file %s constructs the production Stripe client — forbidden by AC1", name)
		}
	}
}

// ---------------------------------------------------------------------
// Digest known-answer + field mutation matrix (AC5)
// ---------------------------------------------------------------------
func TestDigestByteLayoutKnownAnswer(t *testing.T) {
	p := CanonicalProjection{
		StrVersion:      DigestVersion,
		Kind:            KindPrice,
		ObjectID:        "price_x",
		Livemode:        false,
		Active:          true,
		ProductRef:      "prod_x",
		Interval:        "month",
		IntervalCount:   1,
		Currency:        "usd",
		UnitAmount:      9900,
		MetadataPlanKey: "pro",
		StableHandle:    "catalog_price_pro",
	}
	// Hand-compute: fields in fixed order, each uint32 BE length-prefixed.
	var buf bytes.Buffer
	put := func(b []byte) {
		var pre [4]byte
		binary.BigEndian.PutUint32(pre[:], uint32(len(b)))
		buf.Write(pre[:])
		buf.Write(b)
	}
	put([]byte("stripe-catalog-digest-v1"))
	put([]byte("price"))
	put([]byte("price_x"))
	put([]byte("false"))
	put([]byte("true"))
	put([]byte("prod_x"))
	put([]byte("month"))
	put([]byte("1"))
	put([]byte("usd"))
	put([]byte("9900"))
	put([]byte("pro"))
	put([]byte("catalog_price_pro"))
	sum := sha256OfBytes(buf.Bytes())
	if got := p.Digest(); got != sum {
		t.Fatalf("digest layout drift: got %s want %s", got, sum)
	}
}

func sha256OfBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestDigestProviderNoiseIrrelevant(t *testing.T) {
	p1 := PriceObject{Type: KindPrice, ID: "price_1", ProductRef: "prod_1", Livemode: false, Active: true, Currency: "usd", UnitAmount: 9900, Interval: "month", IntervalCount: 1, LookupKey: "catalog_price_pro", Metadata: map[string]string{MetadataPlanKey: "pro", MetadataCatalogHandle: "catalog_price_pro"}, RequestID: "req_aaa", LastResponse: "noise-a"}
	p2 := p1
	p2.RequestID = "req_bbb"
	p2.LastResponse = "different-noise"
	if priceDigest(&p1) != priceDigest(&p2) {
		t.Fatal("provider-added noise changed the digest — canonical projection violated")
	}
}

func TestDigestFieldMutationMatrix(t *testing.T) {
	base := CanonicalProjection{
		StrVersion: DigestVersion, Kind: KindPrice, ObjectID: "price_x", Livemode: true, Active: true,
		ProductRef: "prod_x", Interval: "month", IntervalCount: 1, Currency: "usd", UnitAmount: 9900,
		MetadataPlanKey: "pro", StableHandle: "catalog_price_pro",
	}
	digests := map[string]string{"base": base.Digest()}
	mut := func(name string, f func(*CanonicalProjection)) {
		p := base
		f(&p)
		digests[name] = p.Digest()
	}
	mut("StrVersion", func(p *CanonicalProjection) { p.StrVersion = "stripe-catalog-digest-v999" })
	mut("Kind", func(p *CanonicalProjection) { p.Kind = KindProduct })
	mut("ObjectID", func(p *CanonicalProjection) { p.ObjectID = "price_y" })
	mut("Livemode", func(p *CanonicalProjection) { p.Livemode = false })
	mut("Active", func(p *CanonicalProjection) { p.Active = false })
	mut("ProductRef", func(p *CanonicalProjection) { p.ProductRef = "prod_y" })
	mut("Interval", func(p *CanonicalProjection) { p.Interval = "year" })
	mut("IntervalCount", func(p *CanonicalProjection) { p.IntervalCount = 2 })
	mut("Currency", func(p *CanonicalProjection) { p.Currency = "eur" })
	mut("UnitAmount", func(p *CanonicalProjection) { p.UnitAmount = 9901 })
	mut("MetadataPlanKey", func(p *CanonicalProjection) { p.MetadataPlanKey = "scale" })
	mut("StableHandle", func(p *CanonicalProjection) { p.StableHandle = "catalog_price_scale" })
	seen := map[string]string{}
	for name, d := range digests {
		if prev, ok := seen[d]; ok {
			t.Fatalf("digest collision between %s and %s — projection fields not independently bound", name, prev)
		}
		seen[d] = name
	}
}
