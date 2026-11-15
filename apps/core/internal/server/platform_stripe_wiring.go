// platform_stripe_wiring.go — platform-leg Stripe custody assembly at the
// composition root (TKT-316g, 2026-11-15 platform-leg custody rulings;
// Implementation details §13 of the ticket).
//
// This file is the only production site that binds the platform leg to a
// custody venue. It is reached exclusively from Run() (the production
// entry). RunWithDeps receives the assembled request through Deps — tests
// inject it directly and never touch a live venue.
//
// Custody discipline (binding):
//   - Prod: OpenBao at the two user-authorised, platform-ordinary paths
//     (config.PlatformStripeAPIKeyPathPinned /
//     config.PlatformStripeWebhookSecretPathPinned). Never env — regardless
//     of CSPRNG_STRIPE_DEV_WIRE. The closure is bound once at boot over a
//     Transit client built with the same pattern as newJourneyService
//     (provision.NewOpenBaoTransitClient); plaintext moves only inside
//     WireStripe's construction frame (ADR-047 D9 construction-time
//     reading). No handler or lazily-triggered read exists.
//   - Dev: the two dev-only env names (config.DevStripeSecretKeyEnv /
//     config.DevStripeWebhookSecretEnv), read exactly once at boot, and
//     only when both are present — never a half-populated venue. The
//     publishable key name is recorded for completeness and is never read
//     by core. The dev opt-in (WireStripe's pinned guard) decides whether
//     construction is exercised; the venue alone never unlocks it.
//   - Names and paths only — never a value in a log line, an error, an
//     audit row, a test fixture, or any doc. Errors name the credential
//     class only. **Never logged.**
//   - Lapsed/absent/misconfigured custody at any boot or construction is a
//     fail-closed state: assemble nil, the journey service keeps its
//     fail-closed defaults, construction is refused by class (or simply
//     not exercised), never a partial port and never a devfake fallback.
package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/provision"
)

// platformKVReader is the minimal OpenBao KV v2 read surface the prod
// boot-time unwrap seam needs — exactly the GetSecret shape the pinned
// venue uses (agent.go). *openbao.TransitClient satisfies it; tests inject
// a fake. The two authorised paths carry platform-ordinary material only.
type platformKVReader interface {
	GetSecret(path string) (map[string]string, error)
}

// platformKVFactory builds the KV reader for the configured OpenBao
// address. Production uses defaultPlatformKVFactory; tests inject a fake.
type platformKVFactory func(addr string) (platformKVReader, error)

func defaultPlatformKVFactory(addr string) (platformKVReader, error) {
	// Same construction pattern as newJourneyService (TKT-124): OPENBAO_TOKEN
	// / OPENBAO_CACERT via the provision helper, fail-closed on error.
	return provision.NewOpenBaoTransitClient(addr, 30*time.Second)
}

// transitPlatformStripeUnwrapper is the prod boot-time unwrap closure bound
// to the two user-authorised Transit/KV paths. Plaintext leaves the KV
// read and enters WireStripe's construction frame verbatim; the closure
// stores nothing, logs nothing, and its errors name the credential class
// only. The venue pins exactly one string field per path (the
// credential); any other shape — empty map, multi-field map, empty value —
// is a class-named custody-shape refusal, never a guess.
type transitPlatformStripeUnwrapper struct{ kv platformKVReader }

func (u transitPlatformStripeUnwrapper) Unwrap(_ context.Context, path string) (string, error) {
	m, err := u.kv.GetSecret(path)
	if err != nil {
		return "", errors.New("stripe wiring: platform credential unwrap refused (class: transit read)")
	}
	if len(m) != 1 {
		return "", errors.New("stripe wiring: platform credential unwrap refused (class: transit secret shape)")
	}
	for _, v := range m {
		if strings.TrimSpace(v) == "" {
			return "", errors.New("stripe wiring: platform credential unwrap refused (class: transit secret shape)")
		}
		return v, nil
	}
	// Unreachable: len(m) == 1 guarantees the loop body returns.
	return "", errors.New("stripe wiring: platform credential unwrap refused (class: transit secret shape)")
}

// devPlatformStripeUnwrapper is the dev-venue unwrap closure. It maps ONLY
// the two pinned platform paths to the dev-only env values read once at
// boot — never any other path, never a lazy read, never a log line. Values
// live only inside this closure and are dropped when construction returns.
type devPlatformStripeUnwrapper struct {
	apiKeyPath        string
	webhookSecretPath string
	apiKey            string
	webhookSecret     string
}

func (u devPlatformStripeUnwrapper) Unwrap(_ context.Context, path string) (string, error) {
	switch strings.TrimSpace(path) {
	case u.apiKeyPath:
		return u.apiKey, nil
	case u.webhookSecretPath:
		return u.webhookSecret, nil
	default:
		return "", errors.New("stripe wiring: dev venue unwrap refused (class: dev path)")
	}
}

// assemblePlatformStripeWireRequest builds the platform-leg StripeWireRequest
// Run() hands to the composition. It returns nil when custody is absent or
// misconfigured — the honest fail-closed default; the process still starts
// and every payment consumer keeps its fail-closed refusal.
//
// Prod (isProductionEnvironment(cfg.Env)): always builds the prod
// Transit-bound closure over the two authorised paths. The pinned
// WireStripe guard order is unchanged — a prod process refuses construction
// before the dev flag is consulted — so at this HEAD the prod request is
// assembled but construction is not exercised; the payment path stands
// fail-closed. A boot-time Transit client build failure assembles nil
// (warn, class-only) and the process still starts fail-closed.
//
// Dev (anything else): assembles only when BOTH dev env names are present
// (names-only; empty/absent or partial venues assemble nil). Whether
// construction is exercised stays with the dev opt-in at WireStripe —
// the venue alone never unlocks it. The two server-side names are the only
// ones read; DevStripePublishableKeyEnv is never read anywhere in core.
//
// Account ref: exactly cfg.PlatformStripeAccountRef, which LoadConfig pins
// to "platform-saas" and which is never env-overridable. No tenant leg is
// assembled here — tenant custody is a different venue (TKT-316j) and is
// never derived from platform material.
func assemblePlatformStripeWireRequest(cfg *config.Config, kvFactory platformKVFactory) *StripeWireRequest {
	if cfg == nil {
		return nil
	}
	ref := strings.TrimSpace(cfg.PlatformStripeAccountRef)
	apiPath := strings.TrimSpace(cfg.PlatformStripeAPIKeyPath)
	webhookPath := strings.TrimSpace(cfg.PlatformStripeWebhookSecretPath)
	if ref == "" || apiPath == "" || webhookPath == "" {
		// A misconfigured fixed venue is never repaired by guessing.
		return nil
	}
	newKV := kvFactory
	if newKV == nil {
		newKV = defaultPlatformKVFactory
	}
	if isProductionEnvironment(cfg.Env) {
		kv, err := newKV(cfg.OpenBaoAddr)
		if err != nil || kv == nil {
			// Class-only visibility; never a value. stderr (not the
			// package logger) so the seam stays callable before
			// initLogger and in tests.
			fmt.Fprintf(os.Stderr, "server: platform stripe custody unavailable at boot; payment path stays fail-closed (class: transit client)\n")
			return nil
		}
		return &StripeWireRequest{
			PlatformAccountRef:  ref,
			PlatformAPIKeyPath:  apiPath,
			PlatformWebhookPath: webhookPath,
			Unwrap:              transitPlatformStripeUnwrapper{kv: kv},
		}
	}
	apiKey := strings.TrimSpace(config.GetEnv(config.DevStripeSecretKeyEnv, ""))
	webhookSecret := strings.TrimSpace(config.GetEnv(config.DevStripeWebhookSecretEnv, ""))
	if apiKey == "" || webhookSecret == "" {
		// Dev venue absent or partial — never a half-populated venue.
		return nil
	}
	return &StripeWireRequest{
		PlatformAccountRef:  ref,
		PlatformAPIKeyPath:  apiPath,
		PlatformWebhookPath: webhookPath,
		Unwrap: devPlatformStripeUnwrapper{
			apiKeyPath:        apiPath,
			webhookSecretPath: webhookPath,
			apiKey:            apiKey,
			webhookSecret:     webhookSecret,
		},
	}
}
