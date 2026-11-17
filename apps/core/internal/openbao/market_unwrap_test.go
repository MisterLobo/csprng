package openbao

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openbao/openbao/api/v2"

	"github.com/csprng/core/internal/payments"
)

// marketUnwrapFake is a minimal in-process Transit ask, adapted from
// the openbao_test.go fakeLogical pattern: it seals AES-256-GCM under a
// test-only key with the caller's context bound as the GCM AAD, and
// refuses to open with any other AAD bytes — exactly the Live Transit
// contract this seam consumes. It is not a Transit emulator; it exists
// so the seam's AAD binding, refusal classes, and round-trip can be
// pinned without a vault.
type marketUnwrapFake struct {
	calls          []string
	seals          map[string][]byte // "vault:v1:<token>" -> sealed blob (nonce || ciphertext)
	lastContext    []byte
	decryptCalls   int
	emptyPlaintext bool  // serve an empty plaintext envelope (case v)
	hardErr        error // hard transport failure, if set
}

const marketUnwrapTestMount = "markettest"
const marketUnwrapTestKey = marketUnwrapTestMount + "-market"

func newMarketUnwrapFake() *marketUnwrapFake {
	return &marketUnwrapFake{seals: map[string][]byte{}}
}

func (f *marketUnwrapFake) gcm() (cipher.AEAD, error) {
	key := bytes.Repeat([]byte{0x2a}, 32) // test ONLY — never leaves this file
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal produces a Transit-shaped ciphertext token for pt under aad.
func (f *marketUnwrapFake) seal(pt, aad []byte) (string, error) {
	gcm, err := f.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	blob := append(nonce, gcm.Seal(nil, nonce, pt, aad)...)
	token := "vault:v1:" + base64.StdEncoding.EncodeToString(blob)
	f.seals[token] = blob
	return token, nil
}

func (f *marketUnwrapFake) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	f.calls = append(f.calls, "WRITE "+path)
	if f.hardErr != nil {
		return nil, f.hardErr
	}
	switch {
	case strings.HasSuffix(path, "/encrypt/"+marketUnwrapTestKey):
		ptB64, _ := data["plaintext"].(string)
		pt, err := base64.StdEncoding.DecodeString(ptB64)
		if err != nil {
			return nil, fmt.Errorf("encrypt: bad plaintext encoding")
		}
		aad, err := decodeContextAAD(data)
		if err != nil {
			return nil, err
		}
		token, err := f.seal(pt, aad)
		if err != nil {
			return nil, err
		}
		secret := &api.Secret{Data: map[string]interface{}{}}
		secret.Data["ciphertext"] = token
		return secret, nil
	case strings.HasSuffix(path, "/decrypt/"+marketUnwrapTestKey):
		f.decryptCalls++
		aad, err := decodeContextAAD(data)
		if err != nil {
			return nil, err
		}
		f.lastContext = aad
		ct, _ := data["ciphertext"].(string)
		blob, ok := f.seals[ct]
		if !ok {
			// Live shape: unknown/undecryptable ciphertext is HTTP 400.
			return nil, &api.ResponseError{HTTPMethod: "PUT", StatusCode: 400,
				Errors: []string{"ciphertext cannot be decrypted"}}
		}
		gcm, err := f.gcm()
		if err != nil {
			return nil, err
		}
		nonce, ctBytes := blob[:gcm.NonceSize()], blob[gcm.NonceSize():]
		pt, err := gcm.Open(nil, nonce, ctBytes, aad)
		if err != nil {
			// Live shape: AAD mismatch is the same GCM failure — HTTP 400.
			return nil, &api.ResponseError{HTTPMethod: "PUT", StatusCode: 400,
				Errors: []string{"ciphertext cannot be decrypted"}}
		}
		secret := &api.Secret{Data: map[string]interface{}{}}
		if f.emptyPlaintext {
			secret.Data["plaintext"] = ""
			return secret, nil
		}
		secret.Data["plaintext"] = base64.StdEncoding.EncodeToString(pt)
		return secret, nil
	default:
		return nil, fmt.Errorf("fake: unexpected path %q", path)
	}
}

func (f *marketUnwrapFake) Read(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "READ "+path)
	return nil, fmt.Errorf("fake: unexpected path %q", path)
}

func (f *marketUnwrapFake) Delete(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "DELETE "+path)
	return nil, fmt.Errorf("fake: unexpected path %q", path)
}

func decodeContextAAD(data map[string]interface{}) ([]byte, error) {
	ctxB64, ok := data["context"].(string)
	if !ok || ctxB64 == "" {
		return nil, fmt.Errorf("fake: missing context (AAD)")
	}
	aad, err := base64.StdEncoding.DecodeString(ctxB64)
	if err != nil {
		return nil, fmt.Errorf("fake: bad context encoding")
	}
	return aad, nil
}

func newMarketUnwrapTestClient(f *marketUnwrapFake) *TransitClient {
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

func newTestMarketUnwrapper(t *testing.T, f *marketUnwrapFake) *MarketTransitUnwrapper {
	t.Helper()
	u, err := NewMarketTransitUnwrapper(newMarketUnwrapTestClient(f), marketUnwrapTestMount, marketUnwrapTestKey)
	if err != nil {
		t.Fatalf("NewMarketTransitUnwrapper: %v", err)
	}
	return u
}

const marketTestKID = "tenant/tid_316n/kek/market/v1"

func TestMarketTransitUnwrapperHonorsFullKidAADVerbatim(t *testing.T) {
	f := newMarketUnwrapFake()
	u := newTestMarketUnwrapper(t, f)
	plaintext := []byte("restricted-key-material-for-test-only-32B")
	ct, err := f.seal(plaintext, []byte(marketTestKID))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	got, err := u.UnwrapMarketKey(context.Background(), marketTestKID, []byte(ct))
	if err != nil {
		t.Fatalf("UnwrapMarketKey: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Errorf("plaintext = %q, want %q", got, plaintext)
	}
	if !bytes.Equal(f.lastContext, []byte(marketTestKID)) {
		t.Errorf("AAD context = %q (%d bytes), want byte-exact %q", f.lastContext, len(f.lastContext), marketTestKID)
	}
}

func TestMarketTransitUnwrapperRefusesEmptyKid(t *testing.T) {
	f := newMarketUnwrapFake()
	u := newTestMarketUnwrapper(t, f)
	ct, err := f.seal([]byte("pt"), []byte(marketTestKID))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	got, err := u.UnwrapMarketKey(context.Background(), "", []byte(ct))
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
	if f.decryptCalls != 0 {
		t.Errorf("decryptCalls = %d, want 0 (fail-closed before the wire)", f.decryptCalls)
	}
}

func TestMarketTransitUnwrapperRefusesKidWithTrailingWhitespace(t *testing.T) {
	f := newMarketUnwrapFake()
	u := newTestMarketUnwrapper(t, f)
	ct, err := f.seal([]byte("pt"), []byte(marketTestKID))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	for _, kid := range []string{marketTestKID + "\n", marketTestKID + " ", " " + marketTestKID, marketTestKID + "\r\n"} {
		got, err := u.UnwrapMarketKey(context.Background(), kid, []byte(ct))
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

func TestMarketTransitUnwrapperRefusesEmptyCiphertext(t *testing.T) {
	f := newMarketUnwrapFake()
	u := newTestMarketUnwrapper(t, f)
	got, err := u.UnwrapMarketKey(context.Background(), marketTestKID, nil)
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
	if f.decryptCalls != 0 {
		t.Errorf("decryptCalls = %d, want 0 (fail-closed before the wire)", f.decryptCalls)
	}
}

func TestMarketTransitUnwrapperRefusesAADMismatch(t *testing.T) {
	f := newMarketUnwrapFake()
	u := newTestMarketUnwrapper(t, f)
	// Sealed under v1; the seam is asked to open under v2 — one wrong
	// context byte (the version digit) must refuse, never decrypt.
	kmismatch := "tenant/tid_316n/kek/market/v2"
	ct, err := f.seal([]byte("restricted-key-material-for-test-only-32B"), []byte(marketTestKID))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	got, err := u.UnwrapMarketKey(context.Background(), kmismatch, []byte(ct))
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
}

func TestMarketTransitUnwrapperRefusesEmptyPlaintext(t *testing.T) {
	f := newMarketUnwrapFake()
	f.emptyPlaintext = true
	u := newTestMarketUnwrapper(t, f)
	ct, err := f.seal([]byte("restricted-key-material-for-test-only-32B"), []byte(marketTestKID))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	got, err := u.UnwrapMarketKey(context.Background(), marketTestKID, []byte(ct))
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if got != nil {
		t.Errorf("plaintext = %q, want nil", got)
	}
}

func TestMarketTransitUnwrapperRoundTripThroughFakeTransit(t *testing.T) {
	f := newMarketUnwrapFake()
	u := newTestMarketUnwrapper(t, f)
	plaintext := []byte("restricted-key-material-for-test-only-32B")
	// Full round trip through the fake's encrypt endpoint, i.e. the
	// same wire shape Transit serves, context-bound end to end.
	secret, err := f.Write(marketUnwrapTestMount+"/encrypt/"+marketUnwrapTestKey, map[string]interface{}{
		"plaintext": base64.StdEncoding.EncodeToString(plaintext),
		"context":   base64.StdEncoding.EncodeToString([]byte(marketTestKID)),
	})
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	ct, _ := secret.Data["ciphertext"].(string)
	got, err := u.UnwrapMarketKey(context.Background(), marketTestKID, []byte(ct))
	if err != nil {
		t.Fatalf("UnwrapMarketKey: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Errorf("round-trip plaintext = %q, want %q", got, plaintext)
	}
	if !bytes.Equal(f.lastContext, []byte(marketTestKID)) {
		t.Errorf("AAD context = %q, want byte-exact %q", f.lastContext, marketTestKID)
	}
}

func TestNewMarketTransitUnwrapperRefusesBadConstruction(t *testing.T) {
	f := newMarketUnwrapFake()
	if _, err := NewMarketTransitUnwrapper(nil, marketUnwrapTestMount, marketUnwrapTestKey); err == nil {
		t.Error("nil Transit client accepted")
	}
	if _, err := NewMarketTransitUnwrapper(newMarketUnwrapTestClient(f), "", marketUnwrapTestKey); err == nil {
		t.Error("empty mount slug accepted")
	}
	if _, err := NewMarketTransitUnwrapper(newMarketUnwrapTestClient(f), "../escape", marketUnwrapTestKey); err == nil {
		t.Error("path-escape mount slug accepted")
	}
	if _, err := NewMarketTransitUnwrapper(newMarketUnwrapTestClient(f), marketUnwrapTestMount, "wrongname"); err == nil {
		t.Error("key name outside <mount>-market rejected")
	}
	if _, err := NewMarketTransitUnwrapper(newMarketUnwrapTestClient(f), marketUnwrapTestMount, "markettest"); err == nil {
		t.Error("key without the -market suffix accepted")
	}

}
