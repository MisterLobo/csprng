package authz

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/csprng/core/internal/openbao"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Core JWT mint / Signal-assertion validate / revoke helpers (TKT-070
// Phase 1). Co-located with claims.go: the Claims profile v1
// (sub, tenant_id, roles, aud, iss, exp, iat, kid) is frozen per
// auth.md §2, so this file owns the operations around the profile —
// minting, assertion exchange, tenancy derivation, denial — without
// adding claim fields.
//
// Trust flow (Repair R1–R3): Signal runs the PAKE and issues a
// short-lived assertion; Core validates the assertion's signature +
// issuer, derives tenant_id/roles server-side from the validated sub
// via the membership repository (NEVER copied from the assertion),
// and mints its own JWT profile v1. The wire envelope serialization
// is owned by ADR-017 §3; the interim Phase 1 assertion envelope is
// an HS256 JWT (kid-dispatched, allowlisted) so the exchange path is
// signature-checked end to end while staying hermetic.

// DefaultAccessTTL is the ratified Core access-JWT lifetime
// (ADR-017c D1, 15 minutes). It replaces the interim one-hour value
// as the fail-closed fallback when a MintConfig leaves TTL
// non-positive. The value lives in one named constant — never an
// inline literal at a call site — and MintConfig.TTL still overrides
// it per call (tests pin short windows through that seam).
const DefaultAccessTTL = 15 * time.Minute

// DefaultRefreshTTL is the ratified refresh-credential lifetime
// (ADR-017c D2, 24 hours). It is deliberately a separate constant:
// the refresh leg is the remembered session only and never lengthens
// the access bearer window, which remains the propagation bound.
const DefaultRefreshTTL = 24 * time.Hour

// InterimAccessTTL is retained as a compatibility alias for callers
// outside this ticket's scope (cmd/sync, sudo, the refresh-exchange
// fallback and their tests) so the ADR-017c default lands without
// rewriting those files. New code uses DefaultAccessTTL or
// DefaultRefreshTTL by name; this alias is not a second lifetime.
const InterimAccessTTL = DefaultAccessTTL

// Profile v1 mint defaults (auth.md §2 claim names). The constants
// are fallbacks only: production wiring reads every value from the
// environment (see server.newAuthService) so rotation and
// re-issuance are configuration, never code changes.
const (
	// DefaultCoreIssuer is the `iss` Core mints and validators trust.
	DefaultCoreIssuer = "csprng-core"
	// DefaultCoreAudience is the `aud` Core mints and checks.
	DefaultCoreAudience = "csprng-core"
	// DefaultCoreKid is the `kid` header for Phase 1 HS256 minting.
	DefaultCoreKid = "phase1-hs256"

	// DefaultSignalIssuer is the first entry of the Signal issuer
	// allowlist when no environment override is present.
	DefaultSignalIssuer = "csprng-signal"
	// DefaultSignalKid is the `kid` header Signal assertions carry
	// in Phase 1 (HS256, kid-dispatched).
	DefaultSignalKid = "signal-phase1-hs256"
)

// MintConfig configures Core JWT minting. Issuer/Audience/Kid fall
// back to the DefaultCore* constants when empty; TTL falls back to
// DefaultAccessTTL when non-positive; Now falls back to time.Now
// when nil.
//
// Secret and Keys are mutually exclusive key sources: when Keys is
// non-empty the signing key is Keys[Kid] (fail-closed on unknown
// kid); otherwise Secret is used. Keys is the rotation-ready path —
// adding a kid needs configuration only.
//
// Transit is the OpenBao client for asymmetric JWT signing (TKT-289a).
// When non-nil, MintClaims signs via the Transit sign endpoint rather
// than HS256; the caller must ensure the Transit key exists at the
// configured key path before calling (boot wiring does: see
// server.bootMintTransitClient). An armed config needs NO Secret/Keys —
// the key lives in Transit and is never consulted on this path — and
// the kid must be one of the two credential kids (phase1-hs256,
// bootstrap-phase1-hs256) because the kid selects the Transit key
// (authz.mintTransitKeyForKid); any other kid fails the mint.
type MintConfig struct {
	Issuer   string
	Audience string
	Kid      string
	Secret   []byte
	Keys     map[string][]byte
	TTL      time.Duration
	Now      func() time.Time
	Transit  *openbao.TransitClient

	// SID pins the session id on a minted token. Empty lets the
	// claims envelope mint a fresh opaque sid; rotation pins the
	// incoming sid so the denylist key survives the new access JWT.
	// This is NOT a lifetime override — TTL remains the only one.
	SID string
	// JTI pins the single-use rotation nonce; set only for refresh
	// credentials, never for access tokens.
	JTI string
	// RefreshFamilyID pins the rotation family; set only for refresh
	// credentials, never for access tokens.
	RefreshFamilyID string
	// VerificationKeyFunc is used by MintForAssertion to verify the
	// minted token when the Transit asymmetric path is armed (TKT-289b).
	// It defaults to the production SPKI/Valkey KeyFunc when set.
	VerificationKeyFunc func(kid string) (any, error)
}

// MintCoreJWT mints a Core JWT profile v1 token for sub with the
// server-derived tenantID/roles. The caller MUST have derived
// tenantID/roles via DeriveTenancy (Repair R3) — this function
// validates shape (non-empty sub, known roles, tenant present for
// non-B1 roles) but cannot tell whether the values were derived or
// copied, so the derivation discipline lives at the ExchangeAssertion
// / handler layer by construction (the Assertion type carries no
// tenancy fields to copy from).
func MintCoreJWT(sub, tenantID string, roles []string, cfg MintConfig) (string, error) {
	if sub == "" {
		return "", errors.New("authz: cannot mint: missing sub")
	}
	if len(roles) == 0 {
		return "", errors.New("authz: cannot mint: missing roles")
	}
	for _, r := range roles {
		if _, err := ParseRole(r); err != nil {
			return "", fmt.Errorf("authz: cannot mint: unknown role %q", r)
		}
	}
	b1Only := true
	for _, r := range roles {
		if !Role(r).IsB1Platform() {
			b1Only = false
			break
		}
	}
	if !b1Only && tenantID == "" {
		return "", errors.New("authz: cannot mint: missing tenant_id for non-B1 role")
	}

	issuer := cfg.Issuer
	if issuer == "" {
		issuer = DefaultCoreIssuer
	}
	audience := cfg.Audience
	if audience == "" {
		audience = DefaultCoreAudience
	}
	kid := cfg.Kid
	if kid == "" {
		kid = DefaultCoreKid
	}
	// The signing key is resolved ONLY for the HS256 path: when a Transit
	// client is wired (TKT-289a) the secret is never consulted — Transit
	// holds the key — so an armed mint config needs no symmetric material
	// at all. Requiring one here would force the armed path to keep holding
	// the HS256 secret the migration exists to remove.
	var secret []byte
	if cfg.Transit == nil {
		if len(cfg.Keys) > 0 {
			s, ok := cfg.Keys[kid]
			if !ok || len(s) == 0 {
				return "", fmt.Errorf("authz: cannot mint: no signing key for kid %q", kid)
			}
			secret = s
		} else {
			if len(cfg.Secret) == 0 {
				return "", errors.New("authz: cannot mint: no signing key configured")
			}
			secret = cfg.Secret
		}
	}
	ttl := cfg.TTL
	if ttl <= 0 {
		ttl = DefaultAccessTTL
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	n := now()
	c := Claims{
		Subject:         sub,
		TenantID:        tenantID,
		Roles:           append([]string(nil), roles...),
		Audience:        []string{audience},
		Issuer:          issuer,
		Expiry:          n.Add(ttl).Unix(),
		IssuedAt:        n.Unix(),
		Kid:             kid,
		SessionID:       cfg.SID,
		JTI:             cfg.JTI,
		RefreshFamilyID: cfg.RefreshFamilyID,
	}
	return MintClaims(c, secret, cfg.Transit)
}

// MintServiceIdentity mints a service-identity JWT for a mesh caller
// (TKT-293j §1, the gateway's SubmitEvidence identity). It is a thin
// wrapper over MintCoreJWT: the only difference is that cfg.Issuer is
// FORCED to the caller-supplied `issuer` — the CONFIGURED service
// identity name (Core's CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS
// allowlist value, mirrored on the gateway as
// PROVIDER_JOURNEY_SERVICE_IDENTITY) — never a literal in this
// package and never the Core user-JWT issuer. The issuer is REQUIRED:
// an empty issuer fails closed rather than falling back to
// DefaultCoreIssuer, because a service token that silently carried
// the user-JWT issuer would pass the user allowlist and mask the
// misconfiguration. Everything else (signing key, TTL, Transit
// asymmetric path, role shape) is inherited from MintCoreJWT
// unchanged.
//
// The tenancy contract is 293g ruling (a): the minted JWT carries
// tenant_id + roles, and the interceptor reuses the JWT-claims
// attach. The caller (the AuthService MintServiceIdentity RPC)
// supplies sub/tenantID/roles from gateway configuration — mesh-
// internal only, never from a browser caller.
func MintServiceIdentity(sub, tenantID string, roles []string, issuer string, cfg MintConfig) (string, error) {
	if strings.TrimSpace(issuer) == "" {
		return "", errors.New("authz: cannot mint service identity: missing issuer")
	}
	cfg.Issuer = issuer
	return MintCoreJWT(sub, tenantID, roles, cfg)
}

// ---------------------------------------------------------------------------
// TKT-289a: OpenBao Transit asymmetric mint path (ADR-037)
// ---------------------------------------------------------------------------
//
// The mint side of ADR-037. When a Transit client is wired, claims are handed
// to OpenBao Transit, which signs them with a NON-EXPORTABLE platform key and
// returns the signature — so no holder of a symmetric secret can mint a Core
// assertion (the TKT-106z F21 residual).
//
// THE PATH. OpenBao documents the sign operation as
// POST /transit/sign/:name (openbao/openbao,
// website/content/docs/api/secret/transit.mdx, "Sign data"; fetched
// 2026-10-23), and the platform-mount precedent in this repo builds the same
// logical form (openbao/audit_signing.go: transit/sign/platform-audit-signing).
// The key itself is DECLARED in openbao/mint_signing.go at
// transit/keys/<key-name> — one name per credential class (ADR-037).
//
// THE THREE SHAPES THE WIRE AGREES ON, all pinned below rather than left to a
// server default:
//
//  1. the logical path is transit/sign/<key-name> (NOT <mount>/<key>/sign, and
//     never a path derived from the kid string);
//  2. the request carries the signing input BASE64-encoded under `input`, with
//     hash_algorithm pinned to sha2-256 (RS256 is RSASSA-PKCS1-v1_5 over
//     SHA-256, RFC 7518 §3.3);
//  3. the response signature is wrapped as "vault:v<N>:<standard-base64>" and
//     must be unwrapped and re-encoded URL-safe base64 before it can be the
//     third segment of a JWS.
//
// `signature_algorithm` is pinned to pkcs1v15 for the same reason it matters:
// Transit's documented default for RSA keys is "pss", and a PSS signature
// under an RS256 header is rejected by every RS256 verifier.

const (
	// mintTransitJWSAlg is the JOSE `alg` of the minted token. RS256 is
	// RSASSA-PKCS1-v1_5 + SHA-256, the one asymmetric method the landed
	// validators accept (authz.ValidateClaims' jwt.WithValidMethods,
	// claims.go) and signal's verifier accepts.
	mintTransitJWSAlg = "RS256"

	// mintTransitSignPathPrefix is the logical Transit sign endpoint
	// prefix: <mount>/sign/<key-name>. It is pinned as a literal so the
	// AC3 bar (`grep -rn "transit/sign" .../authz/mint.go`) is non-vacuous,
	// and TestMintTransitSignPathPrefixMatchesMount asserts it equals
	// openbao.SignalAssertionMount + "/sign/" so the literal and the mount
	// constant cannot drift apart.
	mintTransitSignPathPrefix = "transit/sign/"

	// mintTransitHashAlgorithm is the hash Transit applies before signing.
	// sha2-256 is Transit's documented default for RSA keys; pinned
	// explicitly so a server-default change cannot silently produce a
	// token no RS256 verifier accepts.
	mintTransitHashAlgorithm = "sha2-256"

	// mintTransitSignatureAlgorithm pins RSASSA-PKCS1-v1_5. Transit's
	// documented default for RSA keys is PSS ("signature_algorithm
	// (string: \"pss\")"), and PSS is NOT RS256 — an unpinned request
	// yields a PSS signature under an RS256 header, which every RS256
	// verifier rejects.
	mintTransitSignatureAlgorithm = "pkcs1v15"
)

// mintTransitKeyForKid maps a minted `kid` to the platform Transit key that
// signs it, per ADR-037 ("Each credential type gets its own asymmetric
// keypair (distinct kid per type)").
//
// The mapping is EXPLICIT and FAIL-CLOSED: a kid that is not in the table is
// an error, never a path derived from the kid string. The earlier shape
// (strings.TrimPrefix(kid, "transit/") + "/sign") turned an unknown kid into
// an unmapped logical path — the bootstrap kid became
// "bootstrap-phase1-hs256/sign", which is not a Transit endpoint at all — and
// this table is what makes a "kid that maps to nothing" impossible: every kid
// the table admits resolves to a key openbao/mint_signing.go DECLARES.
//
// A kid configured through CSPRNG_JWT_KID that is not one of the two
// credential kids therefore fails the mint loudly rather than signing under an
// undeclared key. That is the intended direction: the kid is part of the
// credential contract (ADR-037), not a free-form key selector.
func mintTransitKeyForKid(kid string) (string, error) {
	switch kid {
	case DefaultCoreKid:
		return openbao.MintSigningKeyName, nil
	case DefaultBootstrapKid:
		return openbao.MintBootstrapSigningKeyName, nil
	default:
		return "", fmt.Errorf("authz: no Transit mint key for kid %q", kid)
	}
}

// mintTransitSignPath returns the logical Transit sign path for kid:
// transit/sign/<key-name>. An empty or unmapped kid is refused.
func mintTransitSignPath(kid string) (string, error) {
	keyName, err := mintTransitKeyForKid(kid)
	if err != nil {
		return "", err
	}
	return mintTransitSignPathPrefix + keyName, nil
}

// mintClaimsTransit signs c via OpenBao Transit's sign endpoint and returns a
// compact JWS. The signing input (base64url header + "." + base64url payload)
// is built here, exactly as a JWS defines it, and handed to Transit to sign —
// Transit returns a signature, never key material.
//
// Fail-closed on every step: an unmapped kid, a marshal failure, a transport
// error, an empty response, a missing signature, or a signature whose envelope
// is not Transit's documented shape all return an error. There is no fallback
// to HS256 — a Transit-configured mint that cannot reach Transit must fail
// rather than silently downgrade.
func mintClaimsTransit(c Claims, transit *openbao.TransitClient) (string, error) {
	signPath, err := mintTransitSignPath(c.Kid)
	if err != nil {
		return "", err
	}

	headerJSON, err := json.Marshal(map[string]interface{}{
		"alg": mintTransitJWSAlg,
		"kid": c.Kid,
	})
	if err != nil {
		return "", fmt.Errorf("authz: marshal jwt header: %w", err)
	}
	payloadJSON, err := json.Marshal(toJWT(c))
	if err != nil {
		return "", fmt.Errorf("authz: marshal claims: %w", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(payloadJSON)

	// Transit's documented sign contract: `input` is base64-encoded
	// (raw bytes are rejected as malformed base64), `hash_algorithm`
	// defaults to sha2-256 for RSA keys and `signature_algorithm`
	// defaults to "pss". Both are pinned (see the constants above).
	input := map[string]interface{}{
		"input":               base64.StdEncoding.EncodeToString([]byte(signingInput)),
		"hash_algorithm":      mintTransitHashAlgorithm,
		"signature_algorithm": mintTransitSignatureAlgorithm,
	}
	resp, err := transit.Logical().Write(signPath, input)
	if err != nil {
		return "", fmt.Errorf("authz: transit sign %s: %w", signPath, err)
	}
	if resp == nil || resp.Data == nil {
		return "", fmt.Errorf("authz: transit sign %s: empty response", signPath)
	}
	sig, ok := resp.Data["signature"].(string)
	if !ok || strings.TrimSpace(sig) == "" {
		return "", fmt.Errorf("authz: transit sign %s: no signature in response", signPath)
	}
	rawSig, err := decodeTransitSignature(sig)
	if err != nil {
		return "", fmt.Errorf("authz: transit sign %s: %w", signPath, err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(rawSig), nil
}

// decodeTransitSignature unwraps Transit's signature envelope into the raw
// signature bytes a JWS carries. Transit returns
// "vault:v<N>:<standard-base64>" (documented sample response for the sign
// endpoint: "vault:v1:MEUCIQCyb869..."), so the JWS third segment is the
// DECODED signature re-encoded URL-safe — splicing the envelope in verbatim
// produces a token no verifier can parse.
//
// Fail-closed on any other shape: a signature that is not
// vault:v<N>:<base64>, or that decodes to zero bytes, is an error.
func decodeTransitSignature(signature string) ([]byte, error) {
	parts := strings.SplitN(signature, ":", 3)
	if len(parts) != 3 || parts[0] != "vault" || !strings.HasPrefix(parts[1], "v") || parts[2] == "" {
		return nil, fmt.Errorf("unexpected signature envelope shape (want vault:vN:<base64>)")
	}
	raw, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("signature is not standard base64: %w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("signature envelope carries no signature bytes")
	}
	return raw, nil
}

// ---------------------------------------------------------------------------
// Signal assertion validation (exchange input)
// ---------------------------------------------------------------------------

// ErrInvalidAssertion is the sentinel for every assertion denial.
// Callers test via errors.Is(err, ErrInvalidAssertion); the typed
// sub-errors distinguish reasons without leaking envelope internals.
var ErrInvalidAssertion = errors.New("authz: invalid assertion")

var (
	errAssertionIssuer    = fmt.Errorf("%w: untrusted iss", ErrInvalidAssertion)
	errAssertionAudience  = fmt.Errorf("%w: aud does not match expected", ErrInvalidAssertion)
	errAssertionExpired   = fmt.Errorf("%w: assertion expired", ErrInvalidAssertion)
	errAssertionSubject   = fmt.Errorf("%w: missing sub", ErrInvalidAssertion)
	errAssertionSig       = fmt.Errorf("%w: signature invalid", ErrInvalidAssertion)
	errAssertionMalformed = fmt.Errorf("%w: malformed assertion", ErrInvalidAssertion)
)

// ErrAssertionReuse is returned by SeenJTIs.CheckAndTrack when an
// assertion `jti` is presented twice within its window (replay).
var ErrAssertionReuse = fmt.Errorf("%w: assertion already used", ErrInvalidAssertion)

// Assertion is the validated Signal short-lived assertion. It
// carries identity only (sub + envelope metadata) — deliberately NO
// tenant_id/roles fields, so Repair R3 ("NEVER copied from the
// assertion") holds by construction: there is nothing to copy.
type Assertion struct {
	Subject  string
	Issuer   string
	Audience []string
	Expiry   int64
	IssuedAt int64
	Kid      string
	JTI      string
}

// ExchangeConfig configures Signal-assertion validation. The
// allowlist + kid dispatch are REQUIRED from day one (auth.md §1
// MUST, Repair R5): an empty AllowedIssuers denies every assertion
// (fail-closed) and an unknown `kid` fails the KeyFunc lookup
// (fail-closed). Single-secret HS256 remains the Phase 1 mechanism;
// the dispatch shape is what makes RS256 + rotation config-only in
// Phase 2.
type ExchangeConfig struct {
	// AllowedIssuers is the trusted Signal issuer allowlist. Must
	// be non-empty; empty denies all.
	AllowedIssuers []string

	// KeyFunc returns the verification key for the assertion's
	// `kid` header. Unknown kids MUST error (see
	// KeyFuncForSecrets). Required.
	KeyFunc func(kid string) (any, error)

	// ExpectedAudience, when non-empty, must appear in the
	// assertion's `aud`.
	ExpectedAudience string

	// SignalHMACKey is the shared secret verifying the CANONICAL
	// HMAC-bytes assertion envelope (see signal_envelope.go). When
	// non-empty, HMAC-shaped bytes validate on the HMAC path;
	// when empty the HMAC form is disabled (fail-closed) and only
	// the interim JWT form validates. Wired from
	// CSPRNG_SIGNAL_HMAC_SECRET (fallback CSPRNG_SIGNAL_SECRET).
	SignalHMACKey []byte

	// Now is the time source for exp checks. Nil means time.Now.
	Now func() time.Time

	// Leeway absorbs clock skew between Signal and Core.
	Leeway time.Duration

	// RefreshExchange, when non-nil, selects the refresh-exchange MODE
	// of this same AuthService.ExchangeAssertion seam: the credential
	// in the request is a Core refresh token and the rotated pair is
	// minted through this function's one mint contract. Nil keeps the
	// Signal-assertion path unchanged (fail-closed). See
	// refresh_exchange.go; ADR-017b D8.
	RefreshExchange *RefreshExchangeConfig
}

// assertionClaims is the jwt/v5 mirror for the Signal assertion
// envelope (identity only — no tenancy, per R3).
type assertionClaims struct {
	Subject  string           `json:"sub"`
	Issuer   string           `json:"iss"`
	Audience jwt.ClaimStrings `json:"aud,omitempty"`
	Expiry   int64            `json:"exp,omitempty"`
	IssuedAt int64            `json:"iat,omitempty"`
	JTI      string           `json:"jti,omitempty"`
}

// GetExpirationTime implements jwt.Claims.
func (a assertionClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	if a.Expiry == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(a.Expiry, 0)), nil
}

// GetIssuedAt implements jwt.Claims.
func (a assertionClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	if a.IssuedAt == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(a.IssuedAt, 0)), nil
}

// GetNotBefore returns nil — Phase 1 assertions carry no `nbf`.
func (a assertionClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }

// GetIssuer implements jwt.Claims.
func (a assertionClaims) GetIssuer() (string, error) { return a.Issuer, nil }

// GetSubject implements jwt.Claims.
func (a assertionClaims) GetSubject() (string, error) { return a.Subject, nil }

// GetAudience implements jwt.Claims.
func (a assertionClaims) GetAudience() (jwt.ClaimStrings, error) { return a.Audience, nil }

// AssertionParams is the Signal-side mint input (tests + interop
// harness). Production Signal code owns its own issuer; Core only
// validates.
type AssertionParams struct {
	Subject  string
	Issuer   string
	Audience string
	Kid      string
	JTI      string
	Expiry   int64
	IssuedAt int64
	Secret   []byte
}

// MintAssertion mints a Signal-style short-lived assertion JWT for
// tests and interop harnesses. HS256 only in Phase 1; the `kid`
// header is set from Kid so Core's dispatch path is exercised.
//
// INTERIM-DEPRECATED (TKT-070 reconciliation): the canonical
// assertion form going forward is the HMAC-bytes envelope
// (MintSignalEnvelope in signal_envelope.go) — Signal never mints
// JWTs. This helper stays until ADR-017 §3 ratifies the final
// envelope, then it is removed (follow-up).
func MintAssertion(p AssertionParams) (string, error) {
	if p.Subject == "" {
		return "", errors.New("authz: cannot mint assertion: missing sub")
	}
	if p.Issuer == "" {
		return "", errors.New("authz: cannot mint assertion: missing iss")
	}
	if len(p.Secret) == 0 {
		return "", errors.New("authz: cannot mint assertion: empty secret")
	}
	ac := assertionClaims{
		Subject:  p.Subject,
		Issuer:   p.Issuer,
		Expiry:   p.Expiry,
		IssuedAt: p.IssuedAt,
		JTI:      p.JTI,
	}
	if p.Audience != "" {
		ac.Audience = jwt.ClaimStrings([]string{p.Audience})
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, ac)
	if p.Kid != "" {
		tok.Header["kid"] = p.Kid
	}
	return tok.SignedString(p.Secret)
}

// ValidateAssertion parses the raw Signal assertion, verifies its
// signature via kid dispatch (fail-closed), and enforces the issuer
// allowlist, audience, expiry, and subject presence. Validation
// order is signature-first so a tampered assertion cannot probe
// semantic error strings.
func ValidateAssertion(raw string, cfg ExchangeConfig) (*Assertion, error) {
	if len(cfg.AllowedIssuers) == 0 {
		return nil, fmt.Errorf("%w: no trusted issuers configured", errAssertionIssuer)
	}
	if cfg.KeyFunc == nil {
		return nil, fmt.Errorf("%w: no verification key configured", errAssertionSig)
	}

	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"HS256", "RS256"}),
		jwt.WithExpirationRequired(),
	}
	if cfg.ExpectedAudience != "" {
		opts = append(opts, jwt.WithAudience(cfg.ExpectedAudience))
	}
	if cfg.Leeway != 0 {
		opts = append(opts, jwt.WithLeeway(cfg.Leeway))
	}
	keyFunc := cfg.KeyFunc
	jwtKeyFunc := func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return keyFunc(kid)
	}

	var parsed assertionClaims
	tok, err := jwt.ParseWithClaims(raw, &parsed, jwtKeyFunc, opts...)
	if err != nil {
		return nil, classifyAssertionError(err)
	}
	if !tok.Valid {
		return nil, fmt.Errorf("%w: token invalid", errAssertionSig)
	}

	if parsed.Subject == "" {
		return nil, errAssertionSubject
	}
	if parsed.Issuer == "" {
		return nil, errAssertionIssuer
	}
	if !IssuerAllowed(parsed.Issuer, cfg.AllowedIssuers) {
		return nil, errAssertionIssuer
	}
	if cfg.ExpectedAudience != "" {
		found := false
		for _, a := range parsed.Audience {
			if a == cfg.ExpectedAudience {
				found = true
				break
			}
		}
		if !found {
			return nil, errAssertionAudience
		}
	}
	if parsed.Expiry == 0 {
		return nil, errAssertionExpired
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	if now().Add(cfg.Leeway).After(time.Unix(parsed.Expiry, 0)) {
		return nil, errAssertionExpired
	}

	kid, _ := tok.Header["kid"].(string)
	return &Assertion{
		Subject:  parsed.Subject,
		Issuer:   parsed.Issuer,
		Audience: []string(parsed.Audience),
		Expiry:   parsed.Expiry,
		IssuedAt: parsed.IssuedAt,
		Kid:      kid,
		JTI:      parsed.JTI,
	}, nil
}

// classifyAssertionError maps jwt/v5 errors onto assertion typed
// errors so the exchange boundary never leaks library internals.
func classifyAssertionError(err error) error {
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return errAssertionExpired
	case errors.Is(err, jwt.ErrTokenSignatureInvalid):
		return errAssertionSig
	case errors.Is(err, jwt.ErrTokenMalformed):
		return fmt.Errorf("%w: %v", errAssertionMalformed, err)
	case errors.Is(err, jwt.ErrTokenInvalidIssuer):
		return errAssertionIssuer
	case errors.Is(err, jwt.ErrTokenInvalidAudience):
		return errAssertionAudience
	case errors.Is(err, jwt.ErrTokenRequiredClaimMissing):
		return errAssertionSig
	case errors.Is(err, jwt.ErrTokenInvalidClaims):
		return errAssertionSig
	case errors.Is(err, jwt.ErrTokenUnverifiable):
		// KeyFunc rejected the key (unknown kid in Phase 1).
		return errAssertionSig
	default:
		return fmt.Errorf("%w: %v", ErrInvalidAssertion, err)
	}
}

// ---------------------------------------------------------------------------
// R3 tenancy derivation (server-side, never from the assertion)
// ---------------------------------------------------------------------------

// Tenancy errors. The exchange handler maps every one onto the same
// generic 401 body so a probe cannot distinguish "unknown user"
// from "no membership" (no enumeration).
var (
	// ErrNoTenancy is returned when the validated sub has no
	// tenancy to mint (unknown user or no active memberships).
	ErrNoTenancy = errors.New("authz: no tenancy for subject")
	// ErrTenancyUnavailable is returned when the membership lookup
	// itself fails (fail-closed: mint nothing on lookup error).
	ErrTenancyUnavailable = errors.New("authz: membership lookup unavailable")
)

// DeriveTenancy derives (tenant_id, roles) server-side from the
// validated subject plus a membership lookup, under the regime the
// request actually carries.
//
// TWO REGIMES, DISPATCHED BY THE RESOLVED CHANNEL (TKT-141 S2,
// ADR-025:47/:108). The channel arrives on the context (see
// tenant_channel.go), resolved by the entry layer from the client's
// routing hint BEFORE this call, so tenancy is never client-presented:
//
//   - CHANNEL PRESENT → the C-side / B2 tenant-channel regime. The
//     presented subject is the tenant-LOCAL login identifier, and the
//     answer comes from that tenant's `ident` + `memberships` tables
//     through the TenantIdentityStore capability. No global table is
//     read, and there is no fallback if the tenant does not know the
//     identifier: a miss is ErrNoTenancy, indistinguishable from a
//     wrong credential (ADR-025:35). This is what makes TenantA's door
//     reveal nothing about TenantB.
//   - CHANNEL ABSENT → the shared regime: B1/ops (shared identity by
//     directive, mints no tenant) and the legacy single-scope rows S5
//     splits. This is the BARE-LOGIN LANDING decided 2026-09-27: a
//     channel-less credential never authenticates a tenancy by
//     inference. The human lands on the channel picker; only a resolved
//     channel reaches the C-side path.
//
// The lexicographically-smallest-tenant pick is GONE (it lived at the
// old mint.go:508-520). A pick is only meaningful when one identity
// holds N memberships — the shared model ADR-025 reverses — and under
// per-tenant identity a C-side human can never accumulate a second
// membership (her second tenancy is a separate identity in a separate
// schema), so the multi-scope case can only be a legacy shared row.
// Serving one of its scopes would re-create the shared cross-tenant
// session ADR-025:104 rejects; and the deny must be UNIFORM, because a
// deny/succeed differential keyed on "this subject holds ≥2 tenancies"
// is itself the linkage signal. Exactly one active membership still
// serves that scope: one membership cannot span tenants, and a
// per-tenant enrollment never adds a membership to the shared row, so
// the deny cannot flip when the same human joins a second tenant.
//
// Subject shape (TKT-100, shared regime): the sub is EITHER a platform
// UUID (parsed directly) OR an email identity (resolved to the platform
// UUID through MembershipRepository.LookupUserIDByEmail under the
// NormalizeEmail rule). Unknown emails deny with ErrNoTenancy — the
// dummy path, indistinguishable from an unknown UUID subject. The minted
// token always carries the resolved UUID, never the raw email (see
// MintForAssertion). On the channel path the sub is byte-exact: a
// tenant-local identifier carries no "@", so no email fold can reach it.
func DeriveTenancy(ctx context.Context, sub string, repo MembershipRepository) (string, []string, error) {
	if sub == "" {
		return "", nil, fmt.Errorf("%w: missing sub", ErrNoTenancy)
	}
	if ch, ok := TenantChannelFrom(ctx); ok {
		return deriveTenancyInChannel(ctx, sub, ch, repo)
	}
	uid, err := resolveSubjectUID(ctx, sub, repo)
	if err != nil {
		return "", nil, err
	}
	return deriveTenancyForUID(ctx, uid, repo)
}

// deriveTenancyInChannel is the C-side / B2 tenant-channel core: the
// presented tenant-local identifier resolves to an identity AND its
// roles inside ONE tenant, using that tenant's tables only.
//
// The store is a narrow OPTIONAL capability (the pii.go pattern), not
// a widened MembershipRepository: widening the shared read contract
// would couple every future repository implementation to tenant
// identity. A repository without the capability fails closed
// (ErrTenancyUnavailable) — it never falls back to the shared path,
// because a channel miss that consults shared rows answers "does this
// human exist elsewhere", and two stores holding one identity is the
// dual-authority class ADR-025:111 bans.
// deriveTenancyFor applies the shared-regime membership-less rule to an
// ALREADY-resolved tenant identity. Split out of deriveTenancyInChannel
// so `MintForAssertion` can reuse the single identity resolution without
// re-reading it (TKT-202) while keeping the tenancy decision in exactly
// one place.
func deriveTenancyFor(ident TenantIdentity) (string, []string, error) {
	if len(ident.Roles) == 0 {
		// An identity with no active grant has no tenancy to mint —
		// the shared-regime rule for a membership-less subject.
		return "", nil, fmt.Errorf("%w: tenant identity carries no active role", ErrNoTenancy)
	}
	return ident.TenantID.String(), ident.SortedRoleStrings(), nil
}

func deriveTenancyInChannel(ctx context.Context, sub string, ch TenantChannel, repo MembershipRepository) (string, []string, error) {
	ident, err := TenantIdentityInChannel(ctx, ch, sub, repo)
	if err != nil {
		return "", nil, err
	}
	return deriveTenancyFor(ident)
}

// TenantIdentityInChannel resolves the presented subject to its
// tenant-local identity inside ONE channel, in whichever form it
// arrived: a tenant-local login identifier, or an EMAIL (TKT-202 — the
// C-side start point per ADR-025:47, which the tenant store cannot key
// on directly because it holds no email column by design).
//
// It is exported because TWO callers need the same resolution and must
// not implement it twice: `deriveTenancyInChannel` for the tenancy, and
// `MintForAssertion` for the subject it stamps into the token. When those
// were separate reads, an email subject resolved for tenancy and then
// failed the second read — a mint that could never succeed for exactly
// the population this change exists to serve. One resolution, one answer.
func TenantIdentityInChannel(ctx context.Context, ch TenantChannel, sub string, repo MembershipRepository) (TenantIdentity, error) {
	store, ok := repo.(TenantIdentityStore)
	if !ok || store == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository lacks tenant-channel identity lookup", ErrTenancyUnavailable)
	}
	if len(sub) > MaxSubLen {
		// Shape is public knowledge (mirrors ResolveRecord's step 1),
		// so rejecting it leaks nothing.
		return TenantIdentity{}, fmt.Errorf("%w: sub is too long", ErrNoTenancy)
	}
	// An email cannot be the `ident.sub` this store keys on, so it takes
	// the anchor + derivation route. The indexer comes off the repository
	// as a narrow capability (BlindIndexProvider) rather than through the
	// signature, so every existing caller is untouched; a repository
	// without it fails CLOSED, never degrading to a plaintext lookup.
	if EmailShapedSub(sub) {
		indexer := blindIndexerFrom(repo)
		if indexer == nil {
			return TenantIdentity{}, fmt.Errorf("%w: repository lacks a blind index capability for email tenancy", ErrTenancyUnavailable)
		}
		ident, err := TenantIdentityForEmailInChannel(ctx, ch, sub, indexer, repo)
		if err != nil {
			switch {
			case errors.Is(err, ErrTenantIdentityNotFound):
				// Unknown in this tenant — the same denial an unknown
				// login identifier gets, so this door discloses nothing
				// about any other tenant.
				return TenantIdentity{}, fmt.Errorf("%w: no tenant identity in channel", ErrNoTenancy)
			case errors.Is(err, ErrNoTenantChannel):
				return TenantIdentity{}, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
			default:
				return TenantIdentity{}, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
			}
		}
		return ident, nil
	}

	ident, err := store.LookupIdentity(ctx, ch, sub)
	switch {
	case err == nil:
		// Resolved inside this tenant.
		return ident, nil
	case errors.Is(err, ErrTenantIdentityNotFound):
		// Unknown HERE. The denial is the same shape as an unknown
		// subject, a wrong credential, or an identity that lives in
		// another tenant, so TenantA's door discloses nothing about
		// TenantB.
		return TenantIdentity{}, fmt.Errorf("%w: no tenant identity in channel", ErrNoTenancy)
	case errors.Is(err, ErrNoTenantChannel):
		return TenantIdentity{}, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
	default:
		return TenantIdentity{}, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
	}
}

// blindIndexerFrom pulls the repository's HMAC capability, if it has one.
// A repository that does not is not an error here — the caller decides
// whether it needed one.
func blindIndexerFrom(repo MembershipRepository) BlindIndexer {
	p, ok := repo.(BlindIndexProvider)
	if !ok {
		return nil
	}
	return p.BlindIndexer()
}

// deriveTenancyForUID is the UUID-keyed SHARED-regime tenancy core
// (channel-less requests: B1/ops + the legacy single-scope rows S5
// splits): B1 check, membership read, and the ambiguity deny. It takes
// a UUID so the email→UUID resolution happens exactly once per
// exchange, not once per layer.
//
// NO PICK. Zero active memberships denies; exactly one serves that
// scope; two or more denies with the SAME generic error (see
// DeriveTenancy's reasoning — a pick would re-create the shared
// cross-tenant session, and a count-dependent outcome would be the
// linkage signal).
//
// A nil repository denies — the exchange endpoint requires a repo by
// construction.
func deriveTenancyForUID(ctx context.Context, uid uuid.UUID, repo MembershipRepository) (string, []string, error) {
	if repo == nil {
		return "", nil, ErrTenancyUnavailable
	}
	ok, err := repo.IsB1Admin(ctx, uid)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
	}
	if ok {
		return "", []string{string(RoleB1PlatformAdmin)}, nil
	}
	ms, err := repo.GetMemberships(ctx, uid)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
	}
	byTenant := make(map[string][]Role)
	for _, m := range ms {
		if !m.IsActive() {
			continue
		}
		t := m.TenantID.String()
		byTenant[t] = append(byTenant[t], m.Role)
	}
	switch len(byTenant) {
	case 0:
		return "", nil, ErrNoTenancy
	case 1:
		// The single scope: no choice is being made, so nothing about
		// any other tenancy is disclosed.
	default:
		// Ambiguous shared identity: deny, and with the SAME message a
		// membership-less subject gets. The message is deliberately not
		// more specific: a handler that branched on (or logged with) a
		// count-dependent string would turn the denial into the
		// "this subject holds ≥2 tenancies" signal ADR-025:35 forbids.
		// Operators recover the cause from the store; the audience gets
		// one indistinguishable denial.
		//
		// The legacy multi-scope population is split per (person,
		// tenant) by S5 (fresh `sub`s, re-registration campaign — never
		// a data move), and the TKT-070 switcher is rewritten in S6.
		return "", nil, ErrNoTenancy
	}
	chosen := ""
	roles := []Role(nil)
	for t, rs := range byTenant {
		chosen, roles = t, rs
	}
	sort.Slice(roles, func(i, j int) bool { return roles[i] < roles[j] })
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = string(r)
	}
	return chosen, out, nil
}

// IsB1TenancyReason reports whether a DeriveTenancy result carries
// the POSITIVE B1 reason: exactly the platform-admin singleton and
// nothing else.
//
// It exists because `tenantID == ""` is a SHAPE, and the shape is
// not the reason. deriveTenancyForUID (above) returns an empty tenant
// with a nil error in exactly one case — an active `b1_admins` row
// (repo.IsB1Admin) — and it says so by returning the role
// `b1.platform_admin`. Every other outcome is either a non-empty
// tenant (a real membership) or an error (no membership, ambiguous
// multi-scope, unknown subject, channel miss). So the empty tenant is
// a CONCLUSION the caller may verify, never a fallback to assume.
//
// TKT-141 F2 (ruling 4 of 4): the shared `PutRecord` writer used to
// read the error's ABSENCE as "therefore B1", which silently admitted
// a bare ErrNoTenancy — "this subject has no memberships" — as the
// operator shape and wrote the verifier tenant-less. That inference
// is now made explicitly, here, by the same predicate the two READ
// gates already use (records.go, pii.go), so the write gate cannot
// accept a tenancy the read gate would call non-B1, or vice versa.
// That agreement is the point: one definition, three call sites.
func IsB1TenancyReason(roles []string) bool {
	if len(roles) != 1 {
		return false
	}
	return Role(roles[0]).IsB1Platform()
}

// ExchangeAssertion runs the full Core exchange: validate the Signal
// assertion, derive tenancy server-side at exchange time (the
// enablement/membership half of the auth.md §1 revocation MUST), and
// mint the Core JWT profile v1. The minted token is re-validated
// before return so a misconfigured MintConfig fails loudly at the
// exchange instead of issuing an unvalidatable token.
//
// String-form entry (interim JWT envelope): validates, then shares
// the MintForAssertion tail with ExchangeAssertionBytes (either
// envelope form, one mint discipline — see signal_envelope.go).
func ExchangeAssertion(ctx context.Context, rawAssertion string, ex ExchangeConfig, mint MintConfig, repo MembershipRepository) (string, *Claims, error) {
	// The refresh-exchange mode is a branch of THIS exchange, not a
	// second mint entry point or a new RPC (ADR-017b D8).
	if ex.RefreshExchange != nil {
		return exchangeAssertionRefresh(ctx, rawAssertion, *ex.RefreshExchange, mint, repo)
	}
	a, err := ValidateAssertion(rawAssertion, ex)
	if err != nil {
		return "", nil, err
	}
	return MintForAssertion(ctx, a, mint, repo)
}

// ---------------------------------------------------------------------------
// TTL-bound in-memory denylist + assertion jti single-use tracker
// ---------------------------------------------------------------------------

// TokenFingerprint returns the hex SHA-256 of an opaque string. On a
// log path it is the log-safe token identifier: the digest appears in
// logs while the raw token never does. In the denylist it derives the
// map key from the validated `sid` claim, so no session id or token
// is stored at rest. A device fingerprint is never an authorization
// input (ADR-017b D2/D5) — the digest here comes only from sid.
func TokenFingerprint(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Denylist is the TTL-bound in-memory revocation set (auth.md §1:
// entries live at most as long as the access lifetime they cancel).
// Keys are digests of session ids (the `sid` claim, ADR-017b D2): one
// revoke covers every access token minted in that session, including
// the unbounded set produced by refresh rotation. No raw token,
// device hint, IP or user-agent is stored or consulted. Values are
// the token's own expiry so entries die with the lifetime they
// cancel — the bound is structural, not timer-based. All methods are
// safe for concurrent use.
type Denylist struct {
	mu      sync.Mutex
	entries map[string]int64
	now     func() time.Time
}

// NewDenylist returns an empty denylist using time.Now.
func NewDenylist() *Denylist {
	return &Denylist{entries: make(map[string]int64), now: time.Now}
}

// Revoke records the session id as revoked until expiryUnix. Sessions
// already past expiry are not stored (they are already dead); entries
// whose lifetime passed are purged lazily on read. The caller MUST
// supply the validated `sid` claim — no token fingerprint fallback.
func (d *Denylist) Revoke(sid string, expiryUnix int64) {
	if d == nil || !validSessionSID(sid) {
		return
	}
	now := d.now
	if now == nil {
		now = time.Now
	}
	if expiryUnix <= now().Unix() {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entries[TokenFingerprint(sid)] = expiryUnix
}

// IsRevoked reports whether the session id is currently denied. An
// unusable sid fails closed (denied) so a caller that skipped claim
// validation cannot turn a missing sid into a bypass. It purges the
// entry when its lifetime has passed (TTL bound), so a
// revoked-then-expired session reads as not-revoked — correct, because
// expiry already denies it.
func (d *Denylist) IsRevoked(sid string) bool {
	if d == nil {
		return true
	}
	if !validSessionSID(sid) {
		return true
	}
	now := d.now
	if now == nil {
		now = time.Now
	}
	key := TokenFingerprint(sid)
	d.mu.Lock()
	defer d.mu.Unlock()
	exp, ok := d.entries[key]
	if !ok {
		return false
	}
	if now().Unix() >= exp {
		delete(d.entries, key)
		return false
	}
	return true
}

// Size returns the live entry count (expired entries purged first).
func (d *Denylist) Size() int {
	if d == nil {
		return 0
	}
	now := d.now
	if now == nil {
		now = time.Now
	}
	cur := now().Unix()
	d.mu.Lock()
	defer d.mu.Unlock()
	for sid, exp := range d.entries {
		if cur >= exp {
			delete(d.entries, sid)
		}
	}
	return len(d.entries)
}

// SeenJTIs is the assertion `jti` single-use tracker (replay
// reject). Entries live until the assertion's own expiry — the same
// TTL-bound shape as the denylist. Assertions without a `jti` are
// not tracked (pass through); the `jti` window values stay OPEN
// pending ADR-017.
type SeenJTIs struct {
	mu   sync.Mutex
	seen map[string]int64
	now  func() time.Time
}

// NewSeenJTIs returns an empty tracker using time.Now.
func NewSeenJTIs() *SeenJTIs {
	return &SeenJTIs{seen: make(map[string]int64), now: time.Now}
}

// CheckAndTrack records jti until expiryUnix and returns nil on
// first use; a second live presentation returns ErrAssertionReuse.
// An empty jti is a no-op nil (untracked). Expired entries are
// purged lazily, so reuse after expiry is allowed — correct, because
// the expired assertion itself no longer validates.
func (s *SeenJTIs) CheckAndTrack(jti string, expiryUnix int64) error {
	if s == nil || jti == "" {
		return nil
	}
	now := s.now
	if now == nil {
		now = time.Now
	}
	cur := now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp, ok := s.seen[jti]; ok {
		if cur < exp {
			return ErrAssertionReuse
		}
		delete(s.seen, jti)
	}
	if expiryUnix <= cur {
		return nil
	}
	s.seen[jti] = expiryUnix
	return nil
}
