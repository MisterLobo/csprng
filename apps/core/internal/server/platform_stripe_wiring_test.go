// Platform-leg Stripe custody assembly tests (TKT-316g, 2026-11-15
// platform-leg custody rulings). Hermetic: fake KV, fake env vectors,
// no live OpenBao, no live Stripe, no network. Names and paths only —
// never a real credential (the vectors below are test literals that
// exist only to prove pass-through, and are never printed).
package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/config"
)

const (
	testPlatformVectorKey    = "dev-api-key-vector-not-a-real-credential"
	testPlatformVectorSecret = "dev-webhook-secret-vector-not-a-real-credential"
)

// pinnedTestConfig returns the platform-leg custody fields exactly as
// LoadConfig pins them, with Env selectable for the dev/prod branch.
func pinnedTestConfig(env string) *config.Config {
	return &config.Config{
		Env:                             env,
		OpenBaoAddr:                     "https://openbao.test:8200",
		PlatformStripeAccountRef:        config.PlatformStripeAccountRefPinned,
		PlatformStripeAPIKeyPath:        config.PlatformStripeAPIKeyPathPinned,
		PlatformStripeWebhookSecretPath: config.PlatformStripeWebhookSecretPathPinned,
	}
}

// fakePlatformKV is the in-memory KV v2 stand-in for the prod unwrap
// seam. It serves a single string field per path (the venue's pinned
// shape) or fails closed.
type fakePlatformKV struct {
	values map[string]map[string]string
	err    error
	calls  int
}

func (f *fakePlatformKV) GetSecret(path string) (map[string]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	v, ok := f.values[path]
	if !ok {
		return nil, errors.New("secret not found")
	}
	return v, nil
}

func fakeKVFactory(kv platformKVReader, err error) platformKVFactory {
	return func(addr string) (platformKVReader, error) { return kv, err }
}

func TestAssemblePlatformStripeWireRequestDevVenueAbsent(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv(config.DevStripeSecretKeyEnv, "")
	t.Setenv(config.DevStripeWebhookSecretEnv, "")
	cfg := pinnedTestConfig("development")
	if req := assemblePlatformStripeWireRequest(cfg, nil); req != nil {
		t.Fatal("absent dev venue must assemble nil (fail-closed)")
	}
}

func TestAssemblePlatformStripeWireRequestDevVenuePartial(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv(config.DevStripeSecretKeyEnv, testPlatformVectorKey)
	t.Setenv(config.DevStripeWebhookSecretEnv, "")
	cfg := pinnedTestConfig("development")
	if req := assemblePlatformStripeWireRequest(cfg, nil); req != nil {
		t.Fatal("partial dev venue must assemble nil — never a half-populated venue")
	}
	t.Setenv(config.DevStripeSecretKeyEnv, "")
	t.Setenv(config.DevStripeWebhookSecretEnv, testPlatformVectorSecret)
	if req := assemblePlatformStripeWireRequest(cfg, nil); req != nil {
		t.Fatal("partial dev venue (webhook only) must assemble nil — never a half-populated venue")
	}
}

func TestAssemblePlatformStripeWireRequestDevVenuePresent(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv(config.DevStripeSecretKeyEnv, testPlatformVectorKey)
	t.Setenv(config.DevStripeWebhookSecretEnv, testPlatformVectorSecret)
	// The publishable key name is never read by core: its presence or
	// absence must not change the assembly.
	t.Setenv(config.DevStripePublishableKeyEnv, "dev-publishable-vector-not-a-real-credential")
	cfg := pinnedTestConfig("development")
	req := assemblePlatformStripeWireRequest(cfg, nil)
	if req == nil {
		t.Fatal("present dev venue must assemble a request")
	}
	if req.PlatformAccountRef != "platform-saas" {
		t.Fatalf("AccountRef = %q, want platform-saas", req.PlatformAccountRef)
	}
	if req.PlatformAPIKeyPath != config.PlatformStripeAPIKeyPathPinned ||
		req.PlatformWebhookPath != config.PlatformStripeWebhookSecretPathPinned {
		t.Fatalf("platform paths = %q / %q, want the pinned authorised paths",
			req.PlatformAPIKeyPath, req.PlatformWebhookPath)
	}
	if req.TenantAccountRef != "" || req.TenantAPIKeyPath != "" || req.TenantWebhookPath != "" {
		t.Fatal("no tenant leg may be assembled from the platform custody venue")
	}
	if req.Unwrap == nil {
		t.Fatal("dev venue must carry the env-backed unwrap closure")
	}
	got, err := req.Unwrap.Unwrap(context.Background(), config.PlatformStripeAPIKeyPathPinned)
	if err != nil || got != testPlatformVectorKey {
		t.Fatalf("dev unwrap of the api-key path failed (err=%v)", err)
	}
	got, err = req.Unwrap.Unwrap(context.Background(), config.PlatformStripeWebhookSecretPathPinned)
	if err != nil || got != testPlatformVectorSecret {
		t.Fatalf("dev unwrap of the webhook path failed (err=%v)", err)
	}
	if _, err := req.Unwrap.Unwrap(context.Background(), "secret/data/stripe/tenant-a/api-key"); err == nil {
		t.Fatal("dev unwrap must refuse any path outside the pinned platform paths")
	} else if strings.Contains(err.Error(), testPlatformVectorKey) || strings.Contains(err.Error(), testPlatformVectorSecret) {
		t.Fatal("unwrap errors must never carry a credential value")
	}
}

func TestAssemblePlatformStripeWireRequestDevVenueFeedsWireStripe(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	t.Setenv(config.DevStripeSecretKeyEnv, testPlatformVectorKey)
	t.Setenv(config.DevStripeWebhookSecretEnv, testPlatformVectorSecret)
	cfg := pinnedTestConfig("development")
	req := assemblePlatformStripeWireRequest(cfg, nil)
	if req == nil {
		t.Fatal("present dev venue must assemble a request")
	}
	wired, err := WireStripe(context.Background(), *req)
	if err != nil {
		t.Fatalf("expected platform-leg construction under the dev opt-in, got %v", err)
	}
	if wired.Tenant != nil {
		t.Fatal("platform-standalone pass must not construct a tenant leg")
	}
	if wired.Platform == nil || wired.PlatformCredentialing == nil || wired.PlatformSubscriptions == nil || wired.PlatformInvoices == nil {
		t.Fatal("platform leg must carry the deposit, credentialing, subscription and invoice ports")
	}
	if wired.RefundBridge == nil {
		t.Fatal("unlocked construction carries the deterministic-refusal bridge")
	}
}

func TestAssemblePlatformStripeWireRequestDevOptInAbsentStaysFailClosed(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "")
	t.Setenv(config.DevStripeSecretKeyEnv, testPlatformVectorKey)
	t.Setenv(config.DevStripeWebhookSecretEnv, testPlatformVectorSecret)
	cfg := pinnedTestConfig("development")
	req := assemblePlatformStripeWireRequest(cfg, nil)
	if req == nil {
		t.Fatal("present dev venue assembles a request even without the opt-in")
	}
	wired, err := WireStripe(context.Background(), *req)
	if err != nil || wired != (StripeWired{}) {
		t.Fatalf("absent opt-in must stay the honest no-op, got %+v, %v", wired, err)
	}
}

func TestAssemblePlatformStripeWireRequestProdBuildsTransitBoundClosure(t *testing.T) {
	t.Setenv("APP_ENV", "prod")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1") // inert in prod — and never consulted by the pinned guard
	kv := &fakePlatformKV{values: map[string]map[string]string{
		config.PlatformStripeAPIKeyPathPinned:        {"credential": testPlatformVectorKey},
		config.PlatformStripeWebhookSecretPathPinned: {"credential": testPlatformVectorSecret},
	}}
	factoryCalls := 0
	factory := func(addr string) (platformKVReader, error) {
		factoryCalls++
		if addr != "https://openbao.test:8200" {
			t.Fatalf("factory addr = %q, want the configured OpenBao address", addr)
		}
		return kv, nil
	}
	cfg := pinnedTestConfig("prod")
	req := assemblePlatformStripeWireRequest(cfg, factory)
	if req == nil {
		t.Fatal("prod venue must assemble the Transit-bound request")
	}
	if factoryCalls != 1 {
		t.Fatalf("factory called %d times, want exactly 1 (boot-time, once)", factoryCalls)
	}
	if req.PlatformAccountRef != "platform-saas" {
		t.Fatalf("AccountRef = %q, want platform-saas", req.PlatformAccountRef)
	}
	// The closure unwraps from the KV at the two pinned paths only.
	got, err := req.Unwrap.Unwrap(context.Background(), config.PlatformStripeAPIKeyPathPinned)
	if err != nil || got != testPlatformVectorKey {
		t.Fatalf("prod unwrap of the api-key path failed (err=%v)", err)
	}
	got, err = req.Unwrap.Unwrap(context.Background(), config.PlatformStripeWebhookSecretPathPinned)
	if err != nil || got != testPlatformVectorSecret {
		t.Fatalf("prod unwrap of the webhook path failed (err=%v)", err)
	}
	// The pinned guard order is unchanged: prod refuses before the dev
	// opt-in is consulted — construction is not exercised in prod.
	wired, err := WireStripe(context.Background(), *req)
	if !errors.Is(err, errStripeWiringProdEnvRefused) {
		t.Fatalf("prod must refuse before consulting the dev flag, got %v", err)
	}
	if wired != (StripeWired{}) {
		t.Fatal("prod refusal must wire nothing")
	}
}

func TestAssemblePlatformStripeWireRequestProdKVFailureFailsClosed(t *testing.T) {
	t.Setenv("APP_ENV", "prod")
	cfg := pinnedTestConfig("prod")
	if req := assemblePlatformStripeWireRequest(cfg, fakeKVFactory(nil, errors.New("transit unreachable"))); req != nil {
		t.Fatal("a Transit client build failure must assemble nil — the process still starts fail-closed")
	}
	if req := assemblePlatformStripeWireRequest(cfg, fakeKVFactory(nil, nil)); req != nil {
		t.Fatal("a nil KV with no error must assemble nil — never a guessed reader")
	}
}

func TestTransitPlatformStripeUnwrapRefusesBadShapes(t *testing.T) {
	for name, tc := range map[string]struct {
		kv   *fakePlatformKV
		path string
	}{
		"transit read error": {
			kv:   &fakePlatformKV{err: errors.New("connection refused")},
			path: config.PlatformStripeAPIKeyPathPinned,
		},
		"missing path": {
			kv:   &fakePlatformKV{values: map[string]map[string]string{}},
			path: config.PlatformStripeAPIKeyPathPinned,
		},
		"multi-field secret refused": {
			kv: &fakePlatformKV{values: map[string]map[string]string{
				config.PlatformStripeAPIKeyPathPinned: {"a": testPlatformVectorKey, "b": testPlatformVectorSecret},
			}},
			path: config.PlatformStripeAPIKeyPathPinned,
		},
		"empty value refused": {
			kv: &fakePlatformKV{values: map[string]map[string]string{
				config.PlatformStripeAPIKeyPathPinned: {"credential": "  "},
			}},
			path: config.PlatformStripeAPIKeyPathPinned,
		},
	} {
		t.Run(name, func(t *testing.T) {
			u := transitPlatformStripeUnwrapper{kv: tc.kv}
			_, err := u.Unwrap(context.Background(), tc.path)
			if err == nil {
				t.Fatal("bad custody shapes must refuse")
			}
			if strings.Contains(err.Error(), testPlatformVectorKey) ||
				strings.Contains(err.Error(), testPlatformVectorSecret) {
				t.Fatal("refusal errors must never carry a credential value")
			}
		})
	}
}

func TestAssemblePlatformStripeWireRequestStagingUsesProdBranch(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1") // never consulted by the assembly branch
	kv := &fakePlatformKV{values: map[string]map[string]string{
		config.PlatformStripeAPIKeyPathPinned:        {"credential": testPlatformVectorKey},
		config.PlatformStripeWebhookSecretPathPinned: {"credential": testPlatformVectorSecret},
	}}
	cfg := pinnedTestConfig("staging")
	req := assemblePlatformStripeWireRequest(cfg, fakeKVFactory(kv, nil))
	if req == nil {
		t.Fatal("staging (prod-class) must assemble the Transit-bound request, never the env venue")
	}
	got, err := req.Unwrap.Unwrap(context.Background(), config.PlatformStripeAPIKeyPathPinned)
	if err != nil || got != testPlatformVectorKey {
		t.Fatalf("staging unwrap failed (err=%v)", err)
	}
}

func TestAssemblePlatformStripeWireRequestMisconfiguredVenueFailsClosed(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv(config.DevStripeSecretKeyEnv, testPlatformVectorKey)
	t.Setenv(config.DevStripeWebhookSecretEnv, testPlatformVectorSecret)
	cfg := pinnedTestConfig("development")
	cfg.PlatformStripeAccountRef = ""
	if req := assemblePlatformStripeWireRequest(cfg, nil); req != nil {
		t.Fatal("an empty account ref must assemble nil — never a guessed custody venue")
	}
	cfg = pinnedTestConfig("development")
	cfg.PlatformStripeAPIKeyPath = ""
	if req := assemblePlatformStripeWireRequest(cfg, nil); req != nil {
		t.Fatal("an empty api-key path must assemble nil — never a guessed custody venue")
	}
	cfg = pinnedTestConfig("development")
	cfg.PlatformStripeWebhookSecretPath = "   "
	if req := assemblePlatformStripeWireRequest(cfg, nil); req != nil {
		t.Fatal("a whitespace webhook path must assemble nil — never a guessed custody venue")
	}
	if req := assemblePlatformStripeWireRequest(nil, nil); req != nil {
		t.Fatal("a nil config must assemble nil — fail-closed")
	}
}

func TestWireStripePlatformStandaloneRefusalIsTotal(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	// Platform sibling-port refusal (webhook path returns empty material):
	// the zero StripeWired is returned — never a partial platform leg.
	kv := &fakePlatformKV{values: map[string]map[string]string{
		config.PlatformStripeAPIKeyPathPinned: {"credential": testPlatformVectorKey},
		// webhook path missing -> unwrap fails -> platform leg refuses
	}}
	req := pinnedTestConfig("development")
	wrapped := &StripeWireRequest{
		PlatformAccountRef:  req.PlatformStripeAccountRef,
		PlatformAPIKeyPath:  req.PlatformStripeAPIKeyPath,
		PlatformWebhookPath: req.PlatformStripeWebhookSecretPath,
		Unwrap:              transitPlatformStripeUnwrapper{kv: kv},
	}
	wired, err := WireStripe(context.Background(), *wrapped)
	if err == nil {
		t.Fatal("platform refusal must surface a class-only error")
	}
	if wired != (StripeWired{}) {
		t.Fatal("platform refusal must wire nothing — never a partial port")
	}
	if strings.Contains(err.Error(), testPlatformVectorKey) {
		t.Fatal("refusal errors must never carry a credential value")
	}
}
