package catalogprovision

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/csprng/core/internal/config"
)

var testCtx2 = context.Background()

// ---------------------------------------------------------------------
// AC9 fixtures (a): parser failure classes — each a separate named
// subtest; each exits non-zero BEFORE any Stripe call.
// ---------------------------------------------------------------------
func TestAC9a_ParserFailuresExitBeforeAnyStripeCall(t *testing.T) {
	base := func() []map[string]interface{} {
		return []map[string]interface{}{
			{"plan_key": "pro", "unit_amount": int64(9900), "currency": "usd", "interval": "month", "interval_count": 1},
			{"plan_key": "scale", "unit_amount": int64(39900), "currency": "usd", "interval": "month", "interval_count": 1},
			{"plan_key": "enterprise-monthly", "unit_amount": int64(150000), "currency": "usd", "interval": "month", "interval_count": 1},
			{"plan_key": "enterprise-annual", "unit_amount": int64(1800000), "currency": "usd", "interval": "year", "interval_count": 1},
		}
	}
	render := func(rows []map[string]interface{}) []byte {
		b, err := json.Marshal(rows)
		if err != nil {
			t.Fatalf("fixture render: %v", err)
		}
		return b
	}
	withRow := func(i int, mutate func(row map[string]interface{})) []byte {
		rows := base()
		mutate(rows[i])
		return render(rows)
	}
	cases := []struct {
		name      string
		source    func() string
		wantClass string
	}{
		{"bad header / unknown cell", func() string {
			return string(withRow(0, func(r map[string]interface{}) { r["charge_amount"] = int64(1) }))
		}, ClassParseSchema},
		{"non-integer unit_amount (fraction)", func() string {
			return string(withRow(0, func(r map[string]interface{}) { r["unit_amount"] = float64(9.9) }))
		}, ClassParseUnitAmount},
		{"non-integer unit_amount (string)", func() string { return string(withRow(0, func(r map[string]interface{}) { r["unit_amount"] = "9900" })) }, ClassParseUnitAmount},
		{"non-integer unit_amount (exponent)", func() string {
			b := render(base())
			return strings.Replace(string(b), `"unit_amount":9900`, `"unit_amount":9.9e3`, 1)
		}, ClassParseUnitAmount},
		{"negative unit_amount", func() string {
			return string(withRow(0, func(r map[string]interface{}) { r["unit_amount"] = int64(-9900) }))
		}, ClassParseUnitAmount},
		{"zero unit_amount", func() string {
			return string(withRow(0, func(r map[string]interface{}) { r["unit_amount"] = int64(0) }))
		}, ClassParseUnitAmount},
		{"interval not in {month,year}", func() string { return string(withRow(0, func(r map[string]interface{}) { r["interval"] = "weekly" })) }, ClassParseInterval},
		{"interval_count != 1", func() string { return string(withRow(0, func(r map[string]interface{}) { r["interval_count"] = 2 })) }, ClassParseIntervalCnt},
		{"metadata.plan_key byte mismatch (case)", func() string { return string(withRow(0, func(r map[string]interface{}) { r["plan_key"] = "Pro" })) }, ClassParseKeyUnknown},
		{"unknown register key (enterprise bare)", func() string {
			return string(withRow(2, func(r map[string]interface{}) { r["plan_key"] = "enterprise" }))
		}, ClassParseKeyUnknown},
		{"non-USD currency", func() string { return string(withRow(0, func(r map[string]interface{}) { r["currency"] = "eur" })) }, ClassParseCurrency},
		{"row count != 4", func() string { return string(render(base()[:1])) }, ClassParseRowCount},
		{"duplicate key", func() string {
			rows := base()
			rows[1] = map[string]interface{}{"plan_key": "pro", "unit_amount": int64(39900), "currency": "usd", "interval": "month", "interval_count": 1}
			return string(render(rows))
		}, ClassParseDuplicateKey},
		{"sixth cell in row (closed schema)", func() string { return string(withRow(0, func(r map[string]interface{}) { r["zz"] = int64(1) })) }, ClassParseSchema},
		{"trailing garbage", func() string { return testPolicyJSON + " garbage" }, ClassParseSchema},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(false)
			_, err := RunProvision(testCtx2, f.deps, []byte(tc.source()), ModeDev, "")
			if err == nil {
				t.Fatal("parser failure was not refused")
			}
			if got := classOf(err); got != tc.wantClass {
				t.Fatalf("class = %q want %q", got, tc.wantClass)
			}
			assertZeroStripeCalls(t, f)
		})
	}
	// invalid UTF-8 is checked before any row parsing
	t.Run("invalid UTF-8", func(t *testing.T) {
		f := newFixture(false)
		_, err := RunProvision(testCtx2, f.deps, []byte{0xff, 0xfe, 0x41}, ModeDev, "")
		if classOf(err) != ClassParseUTF8 {
			t.Fatalf("class = %q want %q", classOf(err), ClassParseUTF8)
		}
		assertZeroStripeCalls(t, f)
	})
}

// ---------------------------------------------------------------------
// AC9 fixtures (b)/(c): prod release-pin present/mismatch/absent —
// non-zero exit before any Stripe call.
// ---------------------------------------------------------------------
func TestAC9b_ProdPinMismatch(t *testing.T) {
	f := newFixture(true) // prod-class posture
	f.deps.Mode = ModeProd
	pin := strings.Repeat("0", 64)
	_, err := RunProvision(testCtx2, f.deps, []byte(testPolicyJSON), ModeProd, pin)
	if classOf(err) != ClassReleasePinMismatch {
		t.Fatalf("class = %q want %q", classOf(err), ClassReleasePinMismatch)
	}
	assertZeroStripeCalls(t, f)
}

func TestAC9c_ProdPinAbsent(t *testing.T) {
	f := newFixture(true)
	f.deps.Mode = ModeProd
	_, err := RunProvision(testCtx2, f.deps, []byte(testPolicyJSON), ModeProd, "")
	if classOf(err) != ClassReleasePinAbsent {
		t.Fatalf("class = %q want %q", classOf(err), ClassReleasePinAbsent)
	}
	assertZeroStripeCalls(t, f)
}

func TestAC9b_ProdPinMatchProceeds(t *testing.T) {
	f := newFixture(true)
	f.deps.Mode = ModeProd
	pin := sha256OfBytes([]byte(testPolicyJSON))
	report, err := RunProvision(testCtx2, f.deps, []byte(testPolicyJSON), ModeProd, pin)
	if err != nil {
		t.Fatalf("pin matched but provision refused: %v", err)
	}
	if len(report.Artefacts) != 4 {
		t.Fatalf("artefacts = %d want 4", len(report.Artefacts))
	}
}

// ---------------------------------------------------------------------
// AC9 fixture (d): ambiguous / missing / prod-lean mode detection —
// refusal BEFORE custody construction, zero Stripe calls.
// ---------------------------------------------------------------------
func TestAC9d_ModeDetectionFailsClosed(t *testing.T) {
	cases := []struct {
		name string
		in   ModeInput
		want string // "" means prod posture; otherwise the refusal class
	}{
		{"explicit release mode wins everywhere", ModeInput{Env: "development", AppEnv: "development", ReleaseMode: true}, ""},
		{"ENV=production ⇒ prod", ModeInput{Env: "production", AppEnv: "development"}, ""},
		{"APP_ENV=staging ⇒ prod", ModeInput{Env: "development", AppEnv: "staging"}, ""},
		{"ENV=prod ⇒ prod", ModeInput{Env: "prod", AppEnv: "dev"}, ""},
		{"both dev ⇒ dev", ModeInput{Env: "development", AppEnv: "dev"}, string(ModeDev)},
		{"missing both ⇒ refuse", ModeInput{Env: "", AppEnv: ""}, ClassModeMissing},
		{"one missing ⇒ refuse", ModeInput{Env: "development", AppEnv: ""}, ClassModeMissing},
		{"other missing ⇒ refuse", ModeInput{Env: "", AppEnv: "development"}, ClassModeMissing},
		{"prod-lean but not ruled token ⇒ refuse", ModeInput{Env: "staging-eu", AppEnv: "staging-eu"}, ClassModeAmbiguous},
		{"unrelated token ⇒ refuse", ModeInput{Env: "qa", AppEnv: "qa"}, ClassModeAmbiguous},
		{"mixed prod/dev ⇒ prod", ModeInput{Env: "production", AppEnv: "dev"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mode, err := DetectMode(tc.in)
			if tc.want == "" {
				if err != nil || mode != ModeProd {
					t.Fatalf("expected prod posture, got mode=%q err=%v", mode, err)
				}
				return
			}
			if tc.want == string(ModeDev) {
				if err != nil || mode != ModeDev {
					t.Fatalf("expected dev posture, got mode=%q err=%v", mode, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected refusal class %q, got mode=%q err=nil", tc.want, mode)
			}
			if classOf(err) != tc.want {
				t.Fatalf("class = %q want %q", classOf(err), tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------
// AC9 fixture (e): dev requires the opt-in + both env names; prod
// never consults the dev flag.
// ---------------------------------------------------------------------
func TestAC9e_DevCustodyRequiresOptInAndBothEnvNames(t *testing.T) {
	lookup := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	devKV := map[string]string{
		"CSPRNG_STRIPE_DEV_WIRE":         "1",
		config.DevStripeSecretKeyEnv:     "testsecret-dev-only-0000000000000000000001",
		config.DevStripeWebhookSecretEnv: "testwh-dev-only-000000000000000000000001",
	}
	custody, err := ConstructCustody(testCtx2, CustodyDeps{Mode: ModeDev, EnvLookup: lookup(devKV)})
	if err != nil {
		t.Fatalf("dev custody with opt-in + both names refused: %v", err)
	}
	if custody.Livemode {
		t.Fatal("dev construction produced livemode=true")
	}
	// Missing opt-in pin:
	noPin := map[string]string{}
	for k, v := range devKV {
		noPin[k] = v
	}
	delete(noPin, "CSPRNG_STRIPE_DEV_WIRE")
	if _, err := ConstructCustody(testCtx2, CustodyDeps{Mode: ModeDev, EnvLookup: lookup(noPin)}); classOf(err) != ClassDevOptInMissing {
		t.Fatalf("class = %q want %q", classOf(err), ClassDevOptInMissing)
	}
	// Missing one env name (partial venue):
	partial := map[string]string{}
	for k, v := range devKV {
		partial[k] = v
	}
	delete(partial, config.DevStripeWebhookSecretEnv)
	if _, err := ConstructCustody(testCtx2, CustodyDeps{Mode: ModeDev, EnvLookup: lookup(partial)}); classOf(err) != ClassDevVenueMissing {
		t.Fatalf("class = %q want %q", classOf(err), ClassDevVenueMissing)
	}
	// Prod posture never consults the dev flag: flag present, KV fake
	// consulted instead, dev env names never read.
	kv := &fakeKV{mapOne: testSecretMap()}
	lookedUp := []string{}
	prodLookup := func(k string) string {
		lookedUp = append(lookedUp, k)
		switch k {
		case "CSPRNG_STRIPE_DEV_WIRE":
			return "1"
		case config.DevStripeSecretKeyEnv:
			return "testsecret-dev-should-never-be-read-00000001"
		case config.DevStripeWebhookSecretEnv:
			return "testwh-dev-should-never-be-read-000000001"
		default:
			return ""
		}
	}
	custodyProd, err := ConstructCustody(testCtx2, CustodyDeps{
		Mode:        ModeProd,
		OpenBaoAddr: "https://localhost:8200",
		EnvLookup:   prodLookup,
		KVFactory:   func(addr string) (KVReader, error) { return kv, nil },
	})
	if err != nil {
		t.Fatalf("prod custody over fake KV: %v", err)
	}
	if !custodyProd.Livemode {
		t.Fatal("prod construction produced livemode=false")
	}
	for _, name := range lookedUp {
		if name == config.DevStripeSecretKeyEnv || name == config.DevStripeWebhookSecretEnv {
			t.Fatalf("prod custody read dev env name %q", name)
		}
	}
}

type fakeKV struct {
	mapOne map[string]string
	secret map[string]string
	getErr error
	calls  []string
}

func (f *fakeKV) GetSecret(path string) (map[string]string, error) {
	f.calls = append(f.calls, path)
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.mapOne, nil
}

func testSecretMap() map[string]string {
	return map[string]string{"api-key": "testsecret-prod-00000000000000000000000001"}
}

func TestAC9e_ProdUnreachableTransitFailsClosed(t *testing.T) {
	f := newFixture(true)
	_ = f
	kv := &fakeKV{getErr: fmt.Errorf("connection refused")}
	_, err := ConstructCustody(testCtx2, CustodyDeps{
		Mode:        ModeProd,
		OpenBaoAddr: "https://localhost:8200",
		EnvLookup:   func(string) string { return "" },
		KVFactory:   func(addr string) (KVReader, error) { return kv, nil },
	})
	if classOf(err) != ClassTransitRead {
		t.Fatalf("class = %q want %q", classOf(err), ClassTransitRead)
	}
}

func TestAC9e_ProdTransitClientFailure(t *testing.T) {
	_, err := ConstructCustody(testCtx2, CustodyDeps{
		Mode:        ModeProd,
		OpenBaoAddr: "https://localhost:9999",
		EnvLookup:   func(string) string { return "" },
		KVFactory:   func(addr string) (KVReader, error) { return nil, fmt.Errorf("dial failed") },
	})
	if classOf(err) != ClassTransitClient {
		t.Fatalf("class = %q want %q", classOf(err), ClassTransitClient)
	}
}

func TestAC9e_ProdSecretShapeRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    map[string]string
		want string
	}{
		{"empty map", map[string]string{}, ClassTransitSecretShape},
		{"multi-field map", map[string]string{"a": "x", "b": "y"}, ClassTransitSecretShape},
		{"empty value", map[string]string{"k": "  "}, ClassTransitSecretShape},
		{"ciphertext at seam", map[string]string{"k": "vault:ciphertext"}, ClassCiphertextAtPlaintext},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kv := &fakeKV{mapOne: tc.m}
			_, err := ConstructCustody(testCtx2, CustodyDeps{
				Mode:        ModeProd,
				OpenBaoAddr: "https://localhost:8200",
				EnvLookup:   func(string) string { return "" },
				KVFactory:   func(addr string) (KVReader, error) { return kv, nil },
			})
			if classOf(err) != tc.want {
				t.Fatalf("class = %q want %q", classOf(err), tc.want)
			}
		})
	}
}

// The prod path must consume the PINNED platform path — no other path.
func TestAC9e_ProdReadsPinnedPathOnly(t *testing.T) {
	kv := &fakeKV{mapOne: testSecretMap()}
	_, err := ConstructCustody(testCtx2, CustodyDeps{
		Mode:        ModeProd,
		OpenBaoAddr: "https://localhost:8200",
		EnvLookup:   func(string) string { return "" },
		KVFactory:   func(addr string) (KVReader, error) { return kv, nil },
	})
	if err != nil {
		t.Fatalf("prod custody: %v", err)
	}
	if len(kv.calls) != 1 || kv.calls[0] != config.PlatformStripeAPIKeyPathPinned {
		t.Fatalf("prod read unpinned paths: %v", kv.calls)
	}
}
