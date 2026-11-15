package catalogprovision

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/provision"
)

// Custody is the construction-time custody product. It exists inside
// the construction frame only; callers drop it when the client is
// built. Plaintext never leaves the frame by construction of the
// call sites.
type Custody struct {
	APIKey   string
	Livemode bool
}

// LivemodeForMode pins the construction-mode livemode class (ADR-012d
// D3; ADR-012e D2): prod ⇒ true; dev ⇒ false.
func LivemodeForMode(m ConstructionMode) bool { return m == ModeProd }

// livemodeForMode is the internal alias.
func livemodeForMode(m ConstructionMode) bool { return LivemodeForMode(m) }

// KVReader is the minimal OpenBao KV v2 read surface the prod unwrap
// needs — the same shape platform_stripe_wiring.go consumes.
type KVReader interface {
	GetSecret(path string) (map[string]string, error)
}

// KVFactory builds the KV reader for the configured OpenBao address.
type KVFactory func(addr string) (KVReader, error)

// DefaultKVFactory mirrors newJourneyService / platform_stripe_wiring
// construction exactly.
func DefaultKVFactory(addr string) (KVReader, error) {
	return provision.NewOpenBaoTransitClient(addr, 30*time.Second)
}

// CustodyDeps bundles the construction inputs. EnvLookup defaults to
// os.Getenv; tests inject fakes. KVFactory defaults to
// DefaultKVFactory.
type CustodyDeps struct {
	Mode        ConstructionMode
	OpenBaoAddr string
	EnvLookup   func(string) string
	KVFactory   KVFactory
}

// ConstructCustody performs the single custody pass at process start.
// Prod: Transit at the ruled platform-ordinary path (the API-key path;
// no webhook leg is provisioned here), always, regardless of any flag.
// Dev: the two dev-only env names + the explicit dev opt-in
// (CSPRNG_STRIPE_DEV_WIRE=1), both required, all-or-nothing. Anything
// else refuses by class — never a partial port, never a
// devfake fallback.
func ConstructCustody(ctx context.Context, d CustodyDeps) (*Custody, error) {
	lookup := d.EnvLookup
	if lookup == nil {
		lookup = os.Getenv
	}
	switch d.Mode {
	case ModeProd:
		kvFactory := d.KVFactory
		if kvFactory == nil {
			kvFactory = DefaultKVFactory
		}
		kv, err := kvFactory(strings.TrimSpace(d.OpenBaoAddr))
		if err != nil || kv == nil {
			return nil, failClass(ClassTransitClient)
		}
		m, err := kv.GetSecret(config.PlatformStripeAPIKeyPathPinned)
		if err != nil {
			return nil, failClass(ClassTransitRead)
		}
		if len(m) != 1 {
			return nil, failClass(ClassTransitSecretShape)
		}
		for _, v := range m {
			v = strings.TrimSpace(v)
			if v == "" {
				return nil, failClass(ClassTransitSecretShape)
			}
			if strings.HasPrefix(v, "vault:") {
				return nil, failClass(ClassCiphertextAtPlaintext)
			}
			return &Custody{APIKey: v, Livemode: true}, nil
		}
		return nil, failClass(ClassTransitSecretShape)
	case ModeDev:
		// Dev opt-in is consulted ONLY in dev posture — never in prod.
		if strings.TrimSpace(lookup("CSPRNG_STRIPE_DEV_WIRE")) != "1" {
			return nil, failClass(ClassDevOptInMissing)
		}
		apiKey := strings.TrimSpace(lookup(config.DevStripeSecretKeyEnv))
		wh := strings.TrimSpace(lookup(config.DevStripeWebhookSecretEnv))
		if apiKey == "" || wh == "" {
			return nil, failClass(ClassDevVenueMissing)
		}
		if strings.HasPrefix(apiKey, "vault:") || strings.HasPrefix(wh, "vault:") {
			return nil, failClass(ClassCiphertextAtPlaintext)
		}
		return &Custody{APIKey: apiKey, Livemode: false}, nil
	default:
		return nil, failClass(ClassModeAmbiguous)
	}
}
