package payments

import (
	"errors"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
)

// The Stripe API version is pinned explicitly; the SDK's default
// is never relied on. The constant below is the only version literal
// in the package and is used at construction.
const stripeAPIVersion = "2026-10-28.endive"

// placeholderAPIKeys is the closed list of obviously-not-valid API key
// values (placeholder and Stripe documentation examples) refused at
// construction.
var placeholderAPIKeys = map[string]struct{}{
	"sk_test_changeme":                 {},
	"changeme":                         {},
	"sk_test_4eC39HqLyjWDarjtT1zdp7dc": {}, // Stripe documentation example
}

func looksPlaceholder(s string) bool {
	_, ok := placeholderAPIKeys[strings.ToLower(strings.TrimSpace(s))]
	return ok
}

// Account is the per-account handle produced by NewAccount: the single
// custody hop per account. It is opaque to callers — constructed only by
// NewAccount, never by struct literal — and carries exactly what the
// thin per-port constructors need: the shared client, the pinned
// Stripe-Version header set, the webhook secret, the account reference,
// the per-call timeout, and the clock.
//
// It never carries a replay ledger or resilience-policy state; each
// thin port builds its own policy over the handle so a deposit-lane
// outage never trips a sibling port's breaker.
type Account struct {
	client        *stripe.Client
	clock         Clock
	webhookSecret string
	apiHeaders    map[string][]string
	accountRef    string
	timeout       time.Duration
}

// NewAccount builds the per-account hop for one account. It refuses,
// with no handle and no fallback instance, when the API key is
// empty/whitespace/placeholder, the webhook secret is
// empty/whitespace, or the optional PerCallTimeout is non-positive.
// Construction is flavor-agnostic: no validation, detection, or
// prefixing logic inspects the key flavor; live-key capability is
// present for the cutover but this lane pins no flavor preference.
func NewAccount(c Credentials) (*Account, error) {
	if strings.TrimSpace(c.APIKey) == "" || looksPlaceholder(c.APIKey) ||
		(!c.APIOnly && strings.TrimSpace(c.WebhookSecret) == "") {
		return nil, errors.New("refusing to build: stripe port requires explicit, non-placeholder credentials")
	}
	// An API-only hop never verifies a webhook; force the field empty so no
	// caller can smuggle fabricated webhook material into an API-only port.
	if c.APIOnly {
		c.WebhookSecret = ""
	}
	timeout := defaultPerCallTimeout
	if c.PerCallTimeout != nil {
		if *c.PerCallTimeout <= 0 {
			return nil, errors.New("refusing to build: per-call timeout must be positive")
		}
		timeout = *c.PerCallTimeout
	}
	clock := c.Clock
	if clock == nil {
		clock = WallClock()
	}
	accountRef := strings.TrimSpace(c.AccountRef)
	if accountRef == "" {
		accountRef = "unknown"
	}

	cfg := &stripe.BackendConfig{
		MaxNetworkRetries: stripe.Int64(0),    // the policy, never the SDK, owns retries
		EnableTelemetry:   stripe.Bool(false), // deterministic wire behavior
	}
	if c.HTTPClient != nil {
		cfg.HTTPClient = c.HTTPClient
	}
	if u := strings.TrimSpace(c.BaseURL); u != "" {
		cfg.URL = stripe.String(u)
	}
	backends := stripe.NewBackendsWithConfig(cfg)
	client := stripe.NewClient(c.APIKey, stripe.WithBackends(backends))

	apiHeaders := map[string][]string{"Stripe-Version": {stripeAPIVersion}}

	return &Account{
		client:        client,
		clock:         clock,
		webhookSecret: c.WebhookSecret,
		apiHeaders:    apiHeaders,
		accountRef:    accountRef,
		timeout:       timeout,
	}, nil
}
