// Market catalogue key unwrap seam (TKT-316n; ADR-041c D5.3 / ADR-041f D5).
//
// MarketTransitUnwrapper is the production OpenBao Transit implementation
// of payments.MarketKeyUnwrapper — the one seam the tenant-MoR market
// mint port (apps/core/internal/payments/market_port.go) knows for the
// custody hop. It exists so the port can unwrap the tenant's market
// restricted key PER CALL AT THE CALL SITE (never at construction,
// never cached, never retained), with the full kid
// `tenant/<tid>/kek/market/v{n}` bound byte-exact as the Transit
// `context` (AAD) — ADR-041c D5.3's AAD binding. Shortening,
// re-deriving, trimming, or defaulting the context is a custody
// defect; this file binds the caller-supplied kid verbatim and
// refuses anything else.
//
// Mount discipline: the Transit mount is bound ONCE, at construction,
// from the mount slug the caller supplies — the per-purpose mount
// convention already in the corpus (the mount sits AT <slug>/, so
// TransitPath(slug) returns <slug> and the key URLs are
// /v1/<slug>/decrypt/<slug>, TKT-089; see TransitClient.Decrypt and
// TransitPath at internal/openbao/kid.go:130). The mount is NEVER
// derived from a request-time string — nothing in the hot path
// re-derives it from the caller's kid or any other caller input.
//
// Fail-closed contract (every refusal returns a non-nil error and a
// nil plaintext; plaintext is never returned on any refusal path):
//
//   - constructor refuses a nil Transit client, an empty mount slug,
//     or a mount slug outside the pinned grammar;
//   - UnwrapMarketKey refuses an already-done context before any wire
//     dial (the pre-flight; cancellation is never a retry signal);
//   - empty kid, or a kid carrying leading/trailing whitespace or a
//     newline, or a kid outside the pinned market grammar —
//     deterministic refusals, wrapped as payments.ErrMarketUnwrapRefused
//     so the port records verdict "unwrap-refused";
//   - empty wrapped ciphertext — deterministic refusal, same sentinel;
//   - a nil response (or a response without plaintext data) surfaces as
//     an error out of TransitClient.Decrypt — never as empty plaintext;
//   - a Transit-answered 400/401/403/404 (bad kid, AAD mismatch,
//     auth-class) is a deterministic refusal — wrapped as
//     payments.ErrMarketUnwrapRefused. Everything else — 429, 5xx,
//     timeouts, unreachable — passes through unwrapped-classification:
//     the port treats it as transient / NO-VERDICT (delivery budget,
//     nak-with-delay), never as a verdict. 429 is deliberately NOT a
//     refusal; payment-side backoff and the breaker own it;
//   - an EMPTY plaintext served by Transit is refused — an empty
//     restricted key is never handed to a wire client.
//
// Per-call network deadline: pinned by the corpus precedent —
// NewTransitClient (internal/openbao/transit.go) builds the
// http.Client with Timeout = TransitClientConfig.Timeout (zero ⇒ 10s),
// and every TransitClient this seam can receive in production MUST be
// built through NewTransitClient. The seam cannot inspect the
// unexported field, so the deadline is used, not re-set: the seam
// refuses to dial with an already-done context and documents the
// transport deadline as binding. Callers must not hand this seam a
// TransitClient built without NewTransitClient; the zero-value
// TransitClient has no pinned deadline and is outside the contract.
//
// Plaintext hygiene: the returned []byte is freshly decoded per call,
// never stored, never logged, never reused; the caller (the port) is
// the one that wipes it at call end. This file's error strings never
// carry kid, ciphertext, or plaintext bytes — kid appears only in
// refusals as the caller supplied it (it is log-safe by contract:
// never a value, never PII) — and never any decrypted material.
package openbao

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	openbaoapi "github.com/openbao/openbao/api/v2"

	"github.com/csprng/core/internal/payments"
)

// marketUnwrapKidPattern pins the full market kid grammar exactly as
// the port derives it (marketKidPattern at
// internal/payments/market_port.go): the tenant segment is the opaque
// id (letters, digits, underscore, hyphen, 1–64), purpose exactly
// `market`, version v{n} with n >= 1. The seam re-checks it fail-closed
// so a caller bypassing the port still cannot smuggle a wider kid into
// a Transit context: nothing outside this grammar is ever bound as AAD.
var marketUnwrapKidPattern = regexp.MustCompile(`^tenant/[A-Za-z0-9_-]{1,64}/kek/market/v[1-9][0-9]{0,6}$`)

// marketMountSlugPattern pins the mount slug accepted at construction:
// lower kebab path segments (a-z0-9 and -/_), one or more, joined by
// single slashes. It deliberately admits the corpus precedent mounts
// ("pii", "transit", "tenant/<slug>") and nothing else — no uppercase,
// no spaces, no leading/trailing slash, no "..", no URL
// metacharacters. A slug outside it is refused at construction, never
// at query time.
var marketMountSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}(/[a-z0-9][a-z0-9_-]{0,63})*$`)

// MarketTransitUnwrapper is the thin Transit-backed implementation of
// payments.MarketKeyUnwrapper. The zero value is not usable: construct
// with NewMarketTransitUnwrapper, which binds the mount once and
// refuses a nil Transit client.
type MarketTransitUnwrapper struct {
	// Transit is the OpenBao Transit client. It MUST be built via
	// NewTransitClient (per-call network deadline pinned there; zero ⇒
	// 10s). Required.
	Transit *TransitClient

	// mount is the TransitPath-derived mount bound once at
	// construction (e.g. `acme`). Never re-derived per call; never
	// caller-supplied at query time.
	mount string

	// key is the purpose KEK bound once at construction, inside the
	// mount (e.g. `acme-market`). It is never re-derived per call.
	key string
}

// compile-time assertion: the seam we publish satisfies the port's
// contract exactly.
var _ payments.MarketKeyUnwrapper = (*MarketTransitUnwrapper)(nil)

// NewMarketTransitUnwrapper builds the seam and binds the Transit
// mount and purpose KEK exactly once. The caller (the wiring seam)
// supplies mountSlug — the tenant's per-purpose TRK mount, `<slug>` —
// and keySlug — the per-purpose key bound inside that same mount,
// conventionally `<slug>-market`. The two arguments must compose:
// keySlug must equal mountSlug + "-market" (or both be pinned-openbao-
// grammar strings). The wire path is /v1/<mount>/decrypt/<key>. Both
// arguments are derived here, at construction, and never again — the
// hot path contains no string derivation from caller input.
func NewMarketTransitUnwrapper(transit *TransitClient, mountSlug, keySlug string) (*MarketTransitUnwrapper, error) {
	if transit == nil {
		return nil, errors.New("openbao: market transit unwrapper requires a Transit client")
	}
	m := strings.TrimSpace(mountSlug)
	if m == "" {
		return nil, errors.New("openbao: market transit unwrapper requires a transit mount slug")
	}
	if !marketMountSlugPattern.MatchString(m) {
		return nil, fmt.Errorf("openbao: market transit unwrapper mount slug %q is outside the pinned grammar", mountSlug)
	}
	k := strings.TrimSpace(keySlug)
	if k == "" {
		return nil, errors.New("openbao: market transit unwrapper requires a purpose key slug")
	}
	if !marketMountSlugPattern.MatchString(k) {
		return nil, fmt.Errorf("openbao: market transit unwrapper key slug %q is outside the pinned grammar", keySlug)
	}
	if k != m+"-market" {
		return nil, errors.New("openbao: market transit unwrapper requires the per-purpose key <mount>-market")
	}
	return &MarketTransitUnwrapper{Transit: transit, mount: TransitPath(m), key: k}, nil
}

// UnwrapMarketKey unwraps the tenant's market restricted key. kid is
// the full caller-supplied kid (e.g. `tenant/<tid>/kek/market/v1`) — it
// is presented to Transit as the `context` AAD byte-exact, never
// trimmed, re-encoded, re-derived or rerouted. wrapped is the opaque
// Transit ciphertext, sent verbatim.
func (u *MarketTransitUnwrapper) UnwrapMarketKey(ctx context.Context, kid string, wrapped []byte) ([]byte, error) {
	if u == nil || u.Transit == nil {
		return nil, fmt.Errorf("openbao: market unwrap refused: unwrapper is not initialised: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if u.mount == "" {
		// A struct built without the constructor has no bound mount;
		// refuse rather than guess one in the hot path.
		return nil, fmt.Errorf("openbao: market unwrap refused: mount was never bound at construction: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("openbao: market unwrap refused before dial (context done): %w",
			payments.ErrMarketUnwrapRefused)
	}
	if kid == "" {
		return nil, fmt.Errorf("openbao: market unwrap refused: kid is empty: %w", payments.ErrMarketUnwrapRefused)
	}
	if strings.TrimLeft(kid, " \t\r\n") != kid || strings.TrimRight(kid, " \t\r\n") != kid {
		return nil, fmt.Errorf("openbao: market unwrap refused: kid carries leading/trailing whitespace or newline: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if !marketUnwrapKidPattern.MatchString(kid) {
		return nil, fmt.Errorf("openbao: market unwrap refused: kid is outside the pinned market grammar: %w",
			payments.ErrMarketUnwrapRefused)
	}
	if len(wrapped) == 0 {
		return nil, fmt.Errorf("openbao: market unwrap refused: wrapped ciphertext is empty: %w",
			payments.ErrMarketUnwrapRefused)
	}
	// The AAD handed to Transit IS the kid — byte-exact, nothing else.
	pt, err := u.Transit.DecryptWithKey(u.mount, u.key, string(wrapped), kid)
	if err != nil {
		return nil, classifyMarketUnwrapError(err)
	}
	if pt == nil || len(pt) == 0 {
		return nil, fmt.Errorf("openbao: market unwrap refused: transit returned empty plaintext: %w",
			payments.ErrMarketUnwrapRefused)
	}
	return pt, nil
}

// classifyMarketUnwrapError splits Transit failures into the two
// verdict classes the port branches on. Deterministic answer classes —
// HTTP 400/401/403/404 (bad kid, AAD mismatch, auth-class, missing
// mount/key) — are wrapped as payments.ErrMarketUnwrapRefused so the
// consumer records verdict-refused. Everything else (429, 5xx, timeout,
// unreachable, unparsable) stays unclassed-as-transient: the port maps
// it to NO-VERDICT, bounded by the delivery budget, never a verdict.
func classifyMarketUnwrapError(err error) error {
	var respErr *openbaoapi.ResponseError
	if errors.As(err, &respErr) {
		switch respErr.StatusCode {
		case 400, 401, 403, 404:
			return fmt.Errorf("openbao: market unwrap refused (transit http %d): %w",
				respErr.StatusCode, payments.ErrMarketUnwrapRefused)
		}
	}
	// TransitClient.Decrypt already prefixes "decrypt: "; keep the
	// chain intact for the port's transient branch.
	return err
}
