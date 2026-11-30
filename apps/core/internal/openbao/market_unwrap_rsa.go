// Market catalog key RSA-arm unwrap seam (TKT-316y; the 2026-11-18
// OAEP ruling; ADR-041f custody).
//
// MarketTransitRSAUnwrapper is the production OpenBao Transit
// implementation of payments.MarketKeyUnwrapper for the RSA-OAEP arm of
// the market custody envelope — the sibling of MarketTransitUnwrapper
// (the AEAD kid-as-AAD binding, market_unwrap.go, byte-frozen). It
// exists so the port can unwrap the tenant's market restricted key PER
// CALL AT THE CALL SITE (never at construction, never cached, never
// retained) when the browser envelope producer wrapped the plaintext
// with a direct RSA-OAEP-SHA256 encryption against the tenant mount's
// `<slug>-market-pub` public half (the 2026-11-18 user ruling;
// RSA-OAEP carries NO AAD anywhere — no context, no kid binding, no
// envelope).
//
// Wire contract (R1/R9 of TKT-316y):
//
//   - the mount is bound ONCE, at construction, from the mount slug the
//     caller supplies — the per-tenant TRK mount `<slug>` (the
//     provisioner's `sys/mounts/<slug>`); the wire path is
//     /v1/<mount>/decrypt/<mount>-market-pub (via TransitPath and
//     TransitClient.DecryptWithKey, never a /v1/transit/... locator);
//   - the key bound inside the mount is EXACTLY `<mount>-market-pub`
//     (the RSA sibling of the `<slug>-market` AEAD purpose key);
//     `<mount>-market` is NOT admissible here;
//   - DecryptWithKey is ALWAYS called with `context == ""` — the
//     transport omits the `context` member entirely when the context is
//     empty (internal/openbao/transit.go), so the RSA-arm decrypt
//     payload carries NO `context` member at all;
//   - the kid `tenant/<tid>/kek/market/v{n}` is validated against the
//     shared grammar for the audit receipt shape ONLY and is NEVER
//     forwarded to Transit on this arm;
//   - no AAD/context is accepted at any call site, ever, on this arm.
//
// Mount discipline: the Transit mount is bound ONCE, at construction,
// from the mount slug the caller supplies. The mount is NEVER derived
// from a request-time string — nothing in the hot path re-derives it
// from the caller's kid or any other caller input.
//
// Fail-closed contract (every refusal returns a non-nil error and a
// nil plaintext; plaintext is never returned on any refusal path):
//
//   - constructor refuses a nil Transit client, an empty mount slug, or
//     a mount slug outside the pinned grammar;
//   - constructor refuses a key slug outside the pinned grammar, and
//     refuses any key slug that is not EXACTLY mount + "-market-pub";
//   - UnwrapMarketKey refuses an already-done context before any wire
//     dial (the pre-flight; cancellation is never a retry signal);
//   - empty kid, a kid carrying leading/trailing whitespace or a
//     newline, or a kid outside the pinned market grammar —
//     deterministic refusals, wrapped as payments.ErrMarketUnwrapRefused
//     so the port records verdict "unwrap-refused";
//   - empty wrapped ciphertext — deterministic refusal, same sentinel;
//   - a nil response (or a response without plaintext data) surfaces as
//     an error out of TransitClient.DecryptWithKey — never as empty
//     plaintext;
//   - a Transit-answered 400/401/403/404 is a deterministic refusal —
//     wrapped as payments.ErrMarketUnwrapRefused. Everything else —
//     429, 5xx, timeouts, unreachable — stays transient: the port maps
//     it to NO-VERDICT (delivery budget, nak-with-delay), never a
//     verdict. 429 is deliberately NOT a refusal; payment-side backoff
//     and the breaker own it;
//   - an EMPTY plaintext served by Transit is refused — an empty
//     restricted key is never handed to a wire client.
//
// Refusal error strings are a fixed, closed set and NEVER echo caller
// bytes: the construction refusals name only the atom (`wrong mount` /
// `wrong key`); the call-time refusals never carry the kid value.
//
// Per-call network deadline: pinned by the corpus precedent —
// NewTransitClient (internal/openbao/transit.go) builds the
// http.Client with Timeout = TransitClientConfig.Timeout (zero ⇒ 10s),
// and every TransitClient this seam can receive in production MUST be
// built through NewTransitClient. The seam cannot inspect the
// unexported field, so the deadline is used, not re-set. Callers must
// not hand this seam a TransitClient built without NewTransitClient;
// the zero-value TransitClient has no pinned deadline and is outside
// the contract.
//
// Plaintext hygiene: the returned []byte is freshly decoded per call,
// never stored, never logged, never reused; the caller (the port) is
// the one that wipes it at call end. This file's error strings never
// carry kid, ciphertext, or plaintext bytes.
//
// 2026-11-19 user ruling (option (1)) — additive note, nothing above is
// rewritten: the "RSA-OAEP carries NO AAD anywhere — no context, no kid
// binding, no envelope" clause is SUPERSEDED as to the WIRE ENVELOPE
// sub-clause by the ruling that Transit mandates the `vault:v1:<base64>`
// wire envelope for RSA-OAEP decrypt. The envelope is composed
// IN-MEMORY AT THE CALL SITE in UnwrapMarketKey for the raw-bytes
// carrier only: when the caller hands raw OAEP bytes, the ciphertext is
// forwarded as `vault:v1:<base64(ct)>` (StdEncoding); when the caller
// hands a payload that already begins with `vault:v` (or, defensively,
// any `vault:` prefix) it passes through verbatim, unchanged. What
// PERSISTS unchanged: RSA-OAEP carries no AAD — no context member is
// ever sent (`context == ""` persists unchanged); the kid-as-AAD /
// kid-as-forwarding pin persists unchanged (the kid is validated for
// the audit receipt shape only and is NEVER forwarded to Transit);
// refusal classification persists unchanged (400/401/403/404 →
// payments.ErrMarketUnwrapRefused; everything else transient).
// A re-paste/re-wrap of the stored cell is NOT required: the cell's
// base64-decoded raw OAEP bytes remain BYTE-COMPATIBLE — the envelope
// is a transport framing composed on each call, never a property of the
// stored ciphertext.
package openbao

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/payments"
)

// The closed set of construction-refusal atoms. The values never echo
// caller bytes; they name only the atom the caller must correct.
var (
	errMarketRSARequiresTransit = errors.New("openbao: market transit rsa unwrapper requires a Transit client")
	errMarketRSAWrongMount      = errors.New("openbao: market transit rsa unwrapper wrong mount")
	errMarketRSAWrongKey        = errors.New("openbao: market transit rsa unwrapper wrong key")
)

// MarketTransitRSAUnwrapper is the thin Transit-backed RSA-arm
// implementation of payments.MarketKeyUnwrapper. The zero value is not
// usable: construct with NewMarketTransitRSAUnwrapper, which binds the
// mount once and refuses a nil Transit client.
type MarketTransitRSAUnwrapper struct {
	// Transit is the OpenBao Transit client. It MUST be built via
	// NewTransitClient (per-call network deadline pinned there; zero ⇒
	// 10s). Required.
	Transit *TransitClient

	// mount is the TransitPath-derived mount bound once at
	// construction (e.g. `acme`). Never re-derived per call; never
	// caller-supplied at query time.
	mount string

	// key is the RSA purpose KEK bound once at construction, inside the
	// mount (e.g. `acme-market-pub`). It is never re-derived per call.
	key string
}

// compile-time assertion: the seam we publish satisfies the port's
// contract exactly.
var _ payments.MarketKeyUnwrapper = (*MarketTransitRSAUnwrapper)(nil)

// NewMarketTransitRSAUnwrapper builds the RSA-arm seam and binds the
// Transit mount and RSA purpose KEK exactly once. The caller (the
// wiring seam) supplies mountSlug — the tenant's per-purpose TRK
// mount, `<slug>` — and keySlug — the RSA sibling key bound inside
// that same mount, conventionally `<slug>-market-pub`. The two
// arguments must compose: keySlug must equal mountSlug + "-market-pub"
// EXACTLY. The wire path is /v1/<mount>/decrypt/<key>. Both arguments
// are derived here, at construction, and never again — the hot path
// contains no string derivation from caller input.
//
// Refusals are a fixed, closed set naming only the atom — never any
// caller bytes:
//   - nil Transit client (requires a Transit client);
//   - empty or out-of-grammar mount slug (wrong mount);
//   - empty or out-of-grammar key slug (wrong key);
//   - keySlug != mountSlug + "-market-pub" (wrong key) — the AEAD
//     `<slug>-market` arm is NOT admissible here.
func NewMarketTransitRSAUnwrapper(transit *TransitClient, mountSlug, keySlug string) (*MarketTransitRSAUnwrapper, error) {
	if transit == nil {
		return nil, errMarketRSARequiresTransit
	}
	m := strings.TrimSpace(mountSlug)
	if m == "" {
		return nil, errMarketRSAWrongMount
	}
	if !marketMountSlugPattern.MatchString(m) {
		return nil, errMarketRSAWrongMount
	}
	k := strings.TrimSpace(keySlug)
	if k == "" {
		return nil, errMarketRSAWrongKey
	}
	if !marketMountSlugPattern.MatchString(k) {
		return nil, errMarketRSAWrongKey
	}
	if k != m+"-market-pub" {
		return nil, errMarketRSAWrongKey
	}
	return &MarketTransitRSAUnwrapper{Transit: transit, mount: TransitPath(m), key: k}, nil
}

// UnwrapMarketKey unwraps the tenant's market restricted key. kid is
// the full caller-supplied kid (e.g. `tenant/<tid>/kek/market/v1`) — it
// is validated against the shared grammar for the audit receipt shape
// ONLY and is NEVER forwarded to Transit on this arm (RSA-OAEP carries
// no AAD; the 2026-11-18 ruling). wrapped is the opaque RSA-OAEP
// ciphertext; a payload already carrying the `vault:` envelope prefix
// is forwarded verbatim, and raw OAEP bytes are framed in-memory as
// `vault:v1:<base64>` at the call site (the 2026-11-19 option (1)
// ruling). The Transit call always carries context == "" so the
// transport omits the `context` member entirely.
func (u *MarketTransitRSAUnwrapper) UnwrapMarketKey(ctx context.Context, kid string, wrapped []byte) ([]byte, error) {
	if u == nil || u.Transit == nil {
		return nil, fmt.Errorf("openbao: market rsa unwrap refused: unwrapper is not initialized: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if u.mount == "" {
		// A struct built without the constructor has no bound mount;
		// refuse rather than guess one in the hot path.
		return nil, fmt.Errorf("openbao: market rsa unwrap refused: mount was never bound at construction: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("openbao: market rsa unwrap refused before dial (context done): %w",
			payments.ErrMarketUnwrapRefused)
	}
	if kid == "" {
		return nil, fmt.Errorf("openbao: market rsa unwrap refused: kid is empty: %w", payments.ErrMarketUnwrapRefused)
	}
	if strings.TrimLeft(kid, " \t\r\n") != kid || strings.TrimRight(kid, " \t\r\n") != kid {
		return nil, fmt.Errorf("openbao: market rsa unwrap refused: kid carries leading/trailing whitespace or newline: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if !marketUnwrapKidPattern.MatchString(kid) {
		return nil, fmt.Errorf("openbao: market rsa unwrap refused: kid is outside the pinned market grammar: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if len(wrapped) == 0 {
		return nil, fmt.Errorf("openbao: market rsa unwrap refused: wrapped ciphertext is empty: %w",
			payments.ErrMarketUnwrapRefused)
	}
	// NO context/AAD is ever sent on this arm — the RSA-OAEP binding
	// carries none. The kid exists for the audit receipt only.
	// Transit mandates the `vault:v1:<base64>` wire envelope for
	// RSA-OAEP decrypt (2026-11-19 option (1) ruling): a payload that
	// already begins with `vault:v` (or, defensively, any `vault:`
	// prefix) passes through verbatim; raw OAEP bytes get the envelope
	// composed in-memory. Composed per call, never stored.
	ct := wrapped
	if !bytes.HasPrefix(ct, []byte("vault:v")) && !bytes.HasPrefix(ct, []byte("vault:")) {
		ct = []byte("vault:v1:" + base64.StdEncoding.EncodeToString(ct))
	}
	pt, err := u.Transit.DecryptWithKey(u.mount, u.key, string(ct), "")
	if err != nil {
		return nil, classifyMarketUnwrapError(err)
	}
	if pt == nil || len(pt) == 0 {
		return nil, fmt.Errorf("openbao: market rsa unwrap refused: transit returned empty plaintext: %w",
			payments.ErrMarketUnwrapRefused)
	}
	return pt, nil
}
