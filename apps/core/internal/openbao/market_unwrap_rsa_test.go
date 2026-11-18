package openbao

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openbao/openbao/api/v2"

	"github.com/csprng/core/internal/payments"
)

// marketRSAUnwrapFake is a recording in-process Transit double for the
// RSA-arm seam. It seals nothing: it serves one canned plaintext on the
// exact decrypt path and RECORDS every request it sees — method path,
// the presence of the `context` member, and the ciphertext bytes. Any
// request carrying a `context` member is refused with a 400 (the live
// Transit answer for a non-derived RSA key handed an AAD), so a wiring
// regression that reintroduces a context fails loudly here instead of
// minting.
type marketRSAUnwrapFake struct {
	calls          []string
	contextPresent []bool
	ciphertexts    []string
	plaintext      []byte
	decryptCalls   int
	emptyPlaintext bool  // serve an empty plaintext envelope
	hardErr        error // hard transport failure, if set
	httpStatus     int   // serve a Transit-answered HTTP status (0 = none)
}

const marketRSATestMount = "markettest"
const marketRSATestKey = marketRSATestMount + "-market-pub"
const marketRSATestKID = "tenant/tid_316y/kek/market/v1"

func newMarketRSAUnwrapFake() *marketRSAUnwrapFake {
	return &marketRSAUnwrapFake{plaintext: []byte("restricted-key-material-for-test-only-32B")}
}

func (f *marketRSAUnwrapFake) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	f.calls = append(f.calls, "WRITE "+path)
	if f.hardErr != nil {
		return nil, f.hardErr
	}
	if !strings.HasSuffix(path, "/decrypt/"+marketRSATestKey) {
		return nil, fmt.Errorf("fake: unexpected path %q", path)
	}
	f.decryptCalls++
	_, sawContext := data["context"]
	f.contextPresent = append(f.contextPresent, sawContext)
	ct, _ := data["ciphertext"].(string)
	f.ciphertexts = append(f.ciphertexts, ct)
	if sawContext {
		return nil, &api.ResponseError{HTTPMethod: "PUT", StatusCode: 400,
			Errors: []string{"context not allowed on non-derived keys"}}
	}
	if f.httpStatus != 0 {
		return nil, &api.ResponseError{HTTPMethod: "PUT", StatusCode: f.httpStatus,
			Errors: []string{"transit refused"}}
	}
	secret := &api.Secret{Data: map[string]interface{}{}}
	if f.emptyPlaintext {
		secret.Data["plaintext"] = ""
		return secret, nil
	}
	secret.Data["plaintext"] = base64.StdEncoding.EncodeToString(f.plaintext)
	return secret, nil
}

func (f *marketRSAUnwrapFake) Read(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "READ "+path)
	return nil, fmt.Errorf("fake: unexpected path %q", path)
}

func (f *marketRSAUnwrapFake) Delete(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "DELETE "+path)
	return nil, fmt.Errorf("fake: unexpected path %q", path)
}

func newMarketRSAUnwrapTestClient(f *marketRSAUnwrapFake) *TransitClient {
	return &TransitClient{
		addr:  "https://test",
		token: "test",
		sysMount: func(path string, input *api.MountInput) error {
			return nil
		},
		sysUnmount: func(path string) error {
			return nil
		},
		logical: f,
		timeout: 5 * time.Second,
	}
}

func TestNewMarketTransitRSAUnwrapperRefusesNilClient(t *testing.T) {
	if _, err := NewMarketTransitRSAUnwrapper(nil, marketRSATestMount, marketRSATestKey); err == nil {
		t.Fatal("nil Transit client accepted")
	}
}

func TestNewMarketTransitRSAUnwrapperRefusesBadConstruction(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	client := newMarketRSAUnwrapTestClient(f)
	cases := []struct {
		name       string
		mount, key string
		wantErr    string
	}{
		{"empty mount", "", marketRSATestKey, "openbao: market transit rsa unwrapper wrong mount"},
		{"whitespace mount", "   ", marketRSATestKey, "openbao: market transit rsa unwrapper wrong mount"},
		{"path-escape mount", "../escape", marketRSATestKey, "openbao: market transit rsa unwrapper wrong mount"},
		{"uppercase mount", "UPPER", marketRSATestKey, "openbao: market transit rsa unwrapper wrong mount"},
		{"space in mount", "a b", marketRSATestKey, "openbao: market transit rsa unwrapper wrong mount"},
		{"empty key", marketRSATestMount, "", "openbao: market transit rsa unwrapper wrong key"},
		{"path-escape key", marketRSATestMount, "../escape", "openbao: market transit rsa unwrapper wrong key"},
		{"key outside mount+pub suffix", marketRSATestMount, "wrongname", "openbao: market transit rsa unwrapper wrong key"},
		{"AEAD arm is refused", marketRSATestMount, marketRSATestMount + "-market", "openbao: market transit rsa unwrapper wrong key"},
		{"key missing the pub suffix", marketRSATestMount, marketRSATestMount + "-market-pu", "openbao: market transit rsa unwrapper wrong key"},
		{"key carries the mount but is not the pinned sibling", marketRSATestMount, "other-market-pub", "openbao: market transit rsa unwrapper wrong key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewMarketTransitRSAUnwrapper(client, tc.mount, tc.key)
			if err == nil {
				t.Fatalf("construction accepted (mount=%q, key=%q)", tc.mount, tc.key)
			}
			if err.Error() != tc.wantErr {
				t.Errorf("err = %q, want the pinned %q (never echoes caller bytes)", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestNewMarketTransitRSAUnwrapperAcceptsPinnedPair(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	if u.mount != marketRSATestMount {
		t.Errorf("bound mount = %q, want %q", u.mount, marketRSATestMount)
	}
	if u.key != marketRSATestKey {
		t.Errorf("bound key = %q, want %q", u.key, marketRSATestKey)
	}
}

// TestNewMarketTransitRSAUnwrapperSlashPair pins the construction as
// landed under the two pinned rules (both names inside
// marketMountSlugPattern; key == mount + "-market-pub"): a
// slash-bearing self-consistent pair is ADMITTED by those rules.
// TKT-316y R9's illustrative example (`tenant/ggwp` +
// `tenant/ggwp-market-pub`) names this pair as refusable, which no
// reading of the two-rule contract admits — flagged to the team lead
// in the landing report; the production call site always passes
// binding.Slug (models.ValidateTenantID shape, single-segment), so the
// ambiguity is unreachable at the call site. This test documents the
// landed contract byte-for-byte; it is not an endorsement of the
// example.
func TestNewMarketTransitRSAUnwrapperSlashPair(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	if _, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), "tenant/ggwp", "tenant/ggwp-market-pub"); err != nil {
		t.Fatalf("two-rule construction refused a self-consistent slash-bearing pair: %v", err)
	}
}

func TestMarketTransitRSAUnwrapperAlwaysCallsDecryptWithKeyWithoutContext(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	got, err := u.UnwrapMarketKey(context.Background(), marketRSATestKID, []byte("vault:v1:ZmFrZQ=="))
	if err != nil {
		t.Fatalf("UnwrapMarketKey: %v", err)
	}
	if string(got) != string(f.plaintext) {
		t.Errorf("plaintext = %q, want the canned bytes", got)
	}
	if f.decryptCalls != 1 {
		t.Fatalf("decryptCalls = %d, want 1", f.decryptCalls)
	}
	for i, saw := range f.contextPresent {
		if saw {
			t.Errorf("request %d carries a `context` member — the RSA arm must carry NONE", i)
		}
	}
	for i, path := range f.calls {
		if strings.Contains(path, "context") {
			t.Errorf("call %d log-path mentions context: %q", i, path)
		}
	}
	if len(f.ciphertexts) != 1 || f.ciphertexts[0] != "vault:v1:ZmFrZQ==" {
		t.Errorf("ciphertext forwarded = %v, want verbatim [vault:v1:ZmFrZQ==]", f.ciphertexts)
	}
}

func TestMarketTransitRSAUnwrapperRefusesKidOutsideGrammarBeforeDial(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	for _, kid := range []string{"not-a-kid", "tenant/x/kek/market/v0", "tenant/x/kek/market/", marketRSATestKID + "\n", " " + marketRSATestKID} {
		got, err := u.UnwrapMarketKey(context.Background(), kid, []byte("vault:v1:ZmFrZQ=="))
		if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
			t.Errorf("kid %q: err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", kid, err)
		}
		if got != nil {
			t.Errorf("kid %q: plaintext = %q, want nil", kid, got)
		}
	}
	if f.decryptCalls != 0 {
		t.Errorf("decryptCalls = %d, want 0 (fail-closed before the wire)", f.decryptCalls)
	}
}

func TestMarketTransitRSAUnwrapperRefusesEmptyKid(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	if got, err := u.UnwrapMarketKey(context.Background(), "", []byte("vault:v1:ZmFrZQ==")); !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	} else if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
	if f.decryptCalls != 0 {
		t.Errorf("decryptCalls = %d, want 0 (fail-closed before the wire)", f.decryptCalls)
	}
}

func TestMarketTransitRSAUnwrapperRefusesEmptyCiphertextBeforeDial(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	if got, err := u.UnwrapMarketKey(context.Background(), marketRSATestKID, nil); !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	} else if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
	if f.decryptCalls != 0 {
		t.Errorf("decryptCalls = %d, want 0 (fail-closed before the wire)", f.decryptCalls)
	}
}

func TestMarketTransitRSAUnwrapperRefusesDoneContextBeforeDial(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := u.UnwrapMarketKey(ctx, marketRSATestKID, []byte("vault:v1:ZmFrZQ==")); !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	} else if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
	if f.decryptCalls != 0 {
		t.Errorf("decryptCalls = %d, want 0 (fail-closed before the wire)", f.decryptCalls)
	}
}

func TestMarketTransitRSAUnwrapperMapsTransit400ToRefusal(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	f.httpStatus = 400
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	if got, err := u.UnwrapMarketKey(context.Background(), marketRSATestKID, []byte("vault:v1:ZmFrZQ==")); !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	} else if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
}

func TestMarketTransitRSAUnwrapperRefusesEmptyPlaintext(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	f.emptyPlaintext = true
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	if got, err := u.UnwrapMarketKey(context.Background(), marketRSATestKID, []byte("vault:v1:ZmFrZQ==")); !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	} else if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
}

// TestMarketTransitRSAUnwrapperComposesVaultEnvelopeForRawOAEPBytes
// pins the 2026-11-19 option (1) ruling at the call site: when the
// caller hands raw RSA-OAEP bytes (what the store carries in
// tenant_ggwp.market_wrapped_api_key.ct), UnwrapMarketKey frames them
// in-memory as `vault:v1:<base64(ct)>` before the Transit dial — never
// forwarding the raw bytes, which Transit rejects with
// `invalid ciphertext: no prefix`. The envelope composition happens per
// call and never mutates the stored cell bytes.
func TestMarketTransitRSAUnwrapperComposesVaultEnvelopeForRawOAEPBytes(t *testing.T) {
	f := newMarketRSAUnwrapFake()
	u, err := NewMarketTransitRSAUnwrapper(newMarketRSAUnwrapTestClient(f), marketRSATestMount, marketRSATestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitRSAUnwrapper: %v", err)
	}
	raw := []byte("OAEP-ish-random-32-bytes") // raw OAEP bytes, no envelope prefix
	got, err := u.UnwrapMarketKey(context.Background(), marketRSATestKID, raw)
	if err != nil {
		t.Fatalf("UnwrapMarketKey: %v", err)
	}
	if string(got) != string(f.plaintext) {
		t.Errorf("plaintext = %q, want the canned bytes", got)
	}
	want := "vault:v1:" + base64.StdEncoding.EncodeToString(raw)
	if len(f.ciphertexts) != 1 || f.ciphertexts[0] != want {
		t.Errorf("ciphertext forwarded = %v, want [%q]", f.ciphertexts, want)
	}
	if len(f.contextPresent) != 1 || f.contextPresent[0] {
		t.Errorf("contextPresent = %v, want [false] (the RSA arm carries no AAD)", f.contextPresent)
	}
}

func TestMarketTransitRSAUnwrapperImplementsThePortContract(t *testing.T) {
	var _ payments.MarketKeyUnwrapper = (*MarketTransitRSAUnwrapper)(nil)
}
