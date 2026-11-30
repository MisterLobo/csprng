package authz

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/csprng/core/internal/openbao"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims is the Phase 1 core-minted JWT claim envelope for csprng/core,
// frozen against docs/architecture/auth.md OPAQUE-first profile and
// docs/architecture/rbac-rls.md §2.3. The exported fields mirror the
// wire-format claim names — sub, tenant_id, roles, aud, iss, exp, iat,
// kid — plus the sid amendment (ADR-017b D2) and the rotation-only
// jti / refresh_family_id carriers. Optional nbf is omitted from the
// JSON tag until a concrete consumer needs it.
//
// Phase 1 invariant (auth.md §1 MUSTs): the sub is a stable opaque
// identifier that never changes across a user's lifetime (no
// reassignment, no recycling after offboard). tenant_id is opaque on
// the wire — never a user-visible slug; the slug is a server-only
// label per tenancy-data.md §1.
//
// Phase 2 readiness (auth.md §4): the validator accepts HS256 today
// and is structured so RS256 + kid rotation can be slotted in via the
// KeyFunc hook without changing this struct or the consumer-facing
// ValidateClaims API.
type Claims struct {
	// Subject is the stable opaque user id (`sub`). Required for any
	// claim — even B1 platform operations carry one so audit logs
	// can attribute the actor.
	Subject string `json:"sub"`

	// TenantID is the opaque tenant id (`tenant_id`). Missing for
	// B1-platform operations (rbac-rls.md §2.3 "missing for B1-
	// platform operations"); required for every other role.
	TenantID string `json:"tenant_id,omitempty"`

	// Roles is the per-tenant role list (`roles[]`). Empty list is a
	// deny by default — every (tenant) request must carry at least
	// one role.
	Roles []string `json:"roles"`

	// Audience (`aud`). Required; validated against the configured
	// expected audience (auth.md §1 "audience scope checked on every
	// call").
	Audience []string `json:"aud"`

	// Issuer (`iss`). Required; validated against the configured
	// issuer allowlist (auth.md §1 "Issuer allowlist plus kid
	// rotation").
	Issuer string `json:"iss"`

	// Expiry (`exp`), Unix seconds. Required; tokens past exp are
	// rejected (auth.md §1 "Short access lifetime" — Phase 1 lifetime
	// is short and the validator enforces it).
	Expiry int64 `json:"exp"`

	// IssuedAt (`iat`), Unix seconds. Optional in v5 default
	// validation but recorded for ops + audit (auth.md records it).
	IssuedAt int64 `json:"iat,omitempty"`

	// Kid (`kid`) is the key id used to sign the token. Phase 1 is
	// a single server secret so any non-empty kid is accepted; Phase
	// 2 will use kid to select per-issuer verification material per
	// auth.md §1.
	Kid string `json:"kid,omitempty"`

	// SessionID (`sid`) is the stable opaque session identifier
	// (ADR-017b D2). It survives refresh rotation and is the sole key
	// of the revocation denylist. A session-scoped token without a
	// well-formed sid is denied with ErrSessionSIDMissing; there is
	// no fingerprint-only fallback.
	SessionID string `json:"sid"`

	// JTI (`jti`) is carried only by refresh credentials: the
	// single-use rotation nonce whose reuse revokes the whole family.
	JTI string `json:"jti,omitempty"`

	// RefreshFamilyID (`refresh_family_id`) groups refresh credentials
	// minted by one rotation chain. It never appears on an access JWT.
	RefreshFamilyID string `json:"refresh_family_id,omitempty"`
}

// jwtClaims is the jwt/v5-compatible mirror of Claims that
// implements jwt.Claims. The library requires the Get* methods to
// bridge into the validator's time/aud/iss/sub checks; we wrap our
// own Claims so application code never sees the jwt/v5 type. The
// conversion is one-line at the parse boundary.
type jwtClaims struct {
	Subject         string   `json:"sub"`
	TenantID        string   `json:"tenant_id,omitempty"`
	Roles           []string `json:"roles"`
	Audience        []string `json:"aud"`
	Issuer          string   `json:"iss"`
	Expiry          int64    `json:"exp"`
	IssuedAt        int64    `json:"iat,omitempty"`
	Kid             string   `json:"kid,omitempty"`
	SessionID       string   `json:"sid"`
	JTI             string   `json:"jti,omitempty"`
	RefreshFamilyID string   `json:"refresh_family_id,omitempty"`
}

// GetExpirationTime implements jwt.Claims.
func (j jwtClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	if j.Expiry == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(j.Expiry, 0)), nil
}

// GetIssuedAt implements jwt.Claims.
func (j jwtClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	if j.IssuedAt == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(j.IssuedAt, 0)), nil
}

// GetNotBefore returns nil — Phase 1 tokens do not carry `nbf`.
func (j jwtClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }

// GetIssuer implements jwt.Claims.
func (j jwtClaims) GetIssuer() (string, error) { return j.Issuer, nil }

// GetSubject implements jwt.Claims.
func (j jwtClaims) GetSubject() (string, error) { return j.Subject, nil }

// GetAudience implements jwt.Claims.
func (j jwtClaims) GetAudience() (jwt.ClaimStrings, error) {
	return jwt.ClaimStrings(j.Audience), nil
}

// toJWT converts our typed Claims to the jwt/v5 mirror used for
// parsing. The mirror exists because the library's ParseWithClaims
// needs the Get* methods (an interface); our wire-format Claims
// struct intentionally omits them so application code can keep
// using the simpler field-only form.
func toJWT(c Claims) jwtClaims {
	// A session-scoped Core JWT always carries a sid. Callers that do
	// not pin one (the legacy mint call sites) get a fresh opaque id
	// here; rotation callers pin the existing sid explicitly so the
	// denylist key survives the new access token. A non-blank but
	// malformed sid is preserved so the validator can deny it rather
	// than silently repairing caller-supplied claims.
	sid := c.SessionID
	if strings.TrimSpace(sid) == "" {
		sid = uuid.NewString()
	}
	return jwtClaims{
		Subject:         c.Subject,
		TenantID:        c.TenantID,
		Roles:           c.Roles,
		Audience:        c.Audience,
		Issuer:          c.Issuer,
		Expiry:          c.Expiry,
		IssuedAt:        c.IssuedAt,
		Kid:             c.Kid,
		SessionID:       sid,
		JTI:             c.JTI,
		RefreshFamilyID: c.RefreshFamilyID,
	}
}

// fromJWT converts back from the library's mirror to our typed
// Claims. The library's parser fills the fields via JSON
// unmarshal, so this is a structural copy.
func fromJWT(j jwtClaims) Claims {
	return Claims{
		Subject:         j.Subject,
		TenantID:        j.TenantID,
		Roles:           j.Roles,
		Audience:        []string(j.Audience),
		Issuer:          j.Issuer,
		Expiry:          j.Expiry,
		IssuedAt:        j.IssuedAt,
		Kid:             j.Kid,
		SessionID:       j.SessionID,
		JTI:             j.JTI,
		RefreshFamilyID: j.RefreshFamilyID,
	}
}

// ErrInvalidClaims is the sentinel returned (wrapped) by ValidateClaims
// on every denial. Callers test via errors.Is(err, ErrInvalidClaims).
// The typed sub-errors below let callers distinguish reasons
// (expiry vs signature vs shape) without leaking jwt/v5 internals.
var ErrInvalidClaims = errors.New("authz: invalid claims")

// ErrSessionSIDMissing is the fail-closed denial for every session-scoped
// path that receives a token with an absent, blank, whitespace-only or
// otherwise malformed `sid` (ADR-017b D2, TKT-416a R1). It wraps
// ErrInvalidClaims so existing callers keep one error family, while a
// session gate can distinguish "no usable session id" from other claim
// defects without reading any device hint.
var ErrSessionSIDMissing = fmt.Errorf("%w: missing or malformed sid", ErrInvalidClaims)

// validSessionSID checks only the structural shape of an opaque session
// id: non-empty, no leading/trailing whitespace and no embedded
// whitespace or control rune. It deliberately does not invent an
// alphabet or a length bound — ADR-017 owns the id contract — but a
// sid that cannot be carried as one clean wire token never becomes a
// denylist key or an authorization predicate.
func validSessionSID(sid string) bool {
	if sid == "" || sid != strings.TrimSpace(sid) {
		return false
	}
	for _, r := range sid {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

var (
	errMissingSubject   = fmt.Errorf("%w: missing sub", ErrInvalidClaims)
	errMissingAudience  = fmt.Errorf("%w: missing aud", ErrInvalidClaims)
	errMissingIssuer    = fmt.Errorf("%w: missing iss", ErrInvalidClaims)
	errMissingRoles     = fmt.Errorf("%w: missing roles", ErrInvalidClaims)
	errMissingTenantID  = fmt.Errorf("%w: missing tenant_id for non-B1 role", ErrInvalidClaims)
	errUnknownRole      = fmt.Errorf("%w: unknown role in claims", ErrInvalidClaims)
	errAudienceMismatch = fmt.Errorf("%w: aud does not match expected", ErrInvalidClaims)
	errIssuerMismatch   = fmt.Errorf("%w: iss does not match expected", ErrInvalidClaims)
	errExpired          = fmt.Errorf("%w: token expired", ErrInvalidClaims)
	errSignature        = fmt.Errorf("%w: signature invalid", ErrInvalidClaims)
	errMalformedJWT     = fmt.Errorf("%w: malformed jwt", ErrInvalidClaims)
)

// ValidateConfig configures the validator. The struct is stable
// across the HS256 (Phase 1) and RS256 (Phase 2) transition so the
// validator can be reconfigured without changing call sites.
//
// Secret / KeyFunc are mutually exclusive: exactly one MUST be set.
// In Phase 1 the server is the sole minter, so Secret is used. In
// Phase 2 KeyFunc will dispatch on the token's `kid` header to the
// right verification key — the validator's signature check is
// unchanged, only the key source moves.
type ValidateConfig struct {
	// ExpectedAudience is the audience the token MUST carry.
	// auth.md §1 ("aud scoping").
	ExpectedAudience string

	// ExpectedIssuer is the issuer the validator trusts. auth.md
	// §1 ("Issuer allowlist plus kid rotation") — Phase 1 is a
	// single issuer; the future allowlist will live here too.
	ExpectedIssuer string

	// Secret is the HMAC key for HS256 verification (Phase 1).
	// Must be set when KeyFunc is nil.
	Secret []byte

	// KeyFunc, if non-nil, returns the verification key for the
	// token's `kid` header. Phase 2 path; ignored when Secret is
	// set.
	KeyFunc func(kid string) (any, error)

	// Now is the time source used for exp checks. Tests inject a
	// fixed clock; production injects time.Now (the default).
	Now func() time.Time

	// Leeway, if non-zero, is applied symmetrically to exp checks
	// to absorb clock skew between minter and validator.
	Leeway time.Duration
}

// ValidateClaims parses the raw JWT string, verifies the signature
// (HS256 in Phase 1, RS256 via KeyFunc in Phase 2), and returns
// the decoded Claims on success. The function layers typed semantic
// checks on top of jwt/v5's parser so the consumer-facing error
// types are stable across the upstream library's evolution.
//
// Validation order (intentional):
//  1. structural parse (jwt/v5 handles this)
//  2. alg ∈ {HS256, RS256}; alg=none rejected (jwt/v5 + our check)
//  3. signature verification with the configured key (jwt/v5)
//  4. iss / aud / exp / roles / sub / sid / tenant_id shape checks
//     (our typed layer; library's WithIssuer/WithAudience/WithExpirationRequired
//     also enforce these in the library's parser, but we re-check
//     so the error types are ours, not jwt/v5's). A malformed sid
//     resolves to ErrSessionSIDMissing.
//
// The order matters: signature checks must run before semantic
// checks so a tampered token cannot probe the validator's error
// strings for live information.
//
// On any failure ValidateClaims returns ErrInvalidClaims (or a
// wrapped form) and a nil *Claims; callers test via errors.Is(err,
// ErrInvalidClaims) or the typed sub-errors above.
func ValidateClaims(raw string, cfg ValidateConfig) (*Claims, error) {
	if cfg.Secret == nil && cfg.KeyFunc == nil {
		return nil, fmt.Errorf("%w: no verification key configured", errSignature)
	}

	parserOpts := []jwt.ParserOption{
		// Reject alg=none explicitly even though jwt/v5's default
		// behaviour rejects it; we set the option so future
		// library default changes don't quietly weaken the
		// contract.
		jwt.WithValidMethods([]string{"HS256", "RS256"}),
		jwt.WithExpirationRequired(),
	}
	if cfg.ExpectedAudience != "" {
		parserOpts = append(parserOpts, jwt.WithAudience(cfg.ExpectedAudience))
	}
	if cfg.ExpectedIssuer != "" {
		parserOpts = append(parserOpts, jwt.WithIssuer(cfg.ExpectedIssuer))
	}
	if cfg.Leeway != 0 {
		parserOpts = append(parserOpts, jwt.WithLeeway(cfg.Leeway))
	}

	keyFunc := cfg.KeyFunc
	if keyFunc == nil {
		keyFunc = func(_ string) (any, error) { return cfg.Secret, nil }
	}
	// Wrap our kid-string-keyfunc into jwt/v5's *jwt.Token-keyfunc.
	jwtKeyFunc := func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return keyFunc(kid)
	}

	var parsed jwtClaims
	tok, err := jwt.ParseWithClaims(raw, &parsed, jwtKeyFunc, parserOpts...)
	if err != nil {
		return nil, classifyJWTError(err)
	}
	if !tok.Valid {
		return nil, fmt.Errorf("%w: token invalid", errSignature)
	}

	// Re-run the semantic checks against our typed errors. The
	// library's parser already enforces sub/iss/aud/exp via
	// options, but our typed-error surface requires the
	// duplicates — otherwise callers would have to import
	// jwt/v5's error types at the boundary.
	c := fromJWT(parsed)
	if c.Subject == "" {
		return nil, errMissingSubject
	}
	// Session-scoped validation: a token without a usable sid is not a
	// legacy session-less bearer — it is denied, with one sentinel,
	// before any revocation lookup can fall back to a fingerprint.
	if !validSessionSID(c.SessionID) {
		return nil, ErrSessionSIDMissing
	}
	if c.Issuer == "" {
		return nil, errMissingIssuer
	}
	if cfg.ExpectedIssuer != "" && c.Issuer != cfg.ExpectedIssuer {
		return nil, errIssuerMismatch
	}
	if len(c.Audience) == 0 {
		return nil, errMissingAudience
	}
	if cfg.ExpectedAudience != "" {
		found := false
		for _, a := range c.Audience {
			if a == cfg.ExpectedAudience {
				found = true
				break
			}
		}
		if !found {
			return nil, errAudienceMismatch
		}
	}
	if len(c.Roles) == 0 {
		return nil, errMissingRoles
	}
	for _, rs := range c.Roles {
		if _, err := ParseRole(rs); err != nil {
			return nil, fmt.Errorf("%w: %v", errUnknownRole, err)
		}
	}

	// tenant_id is required unless every role is a B1-platform role.
	b1Only := true
	for _, rs := range c.Roles {
		r := Role(rs)
		if !r.IsB1Platform() {
			b1Only = false
			break
		}
	}
	if !b1Only && c.TenantID == "" {
		return nil, errMissingTenantID
	}

	// Expiry re-check on top of the library's check, so the typed
	// error is ours rather than jwt/v5's ErrTokenExpired.
	if c.Expiry == 0 {
		return nil, errExpired
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	exp := time.Unix(c.Expiry, 0)
	if now().Add(cfg.Leeway).After(exp) {
		return nil, errExpired
	}

	return &c, nil
}

// classifyJWTError maps jwt/v5's error types to our typed errors.
// jwt/v5 returns errors wrapped with ErrTokenExpired, ErrTokenSignatureInvalid,
// ErrTokenMalformed etc. We map these to the typed errors that
// tests assert against so the consumer-facing surface stays
// stable across the library's evolution.
func classifyJWTError(err error) error {
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return errExpired
	case errors.Is(err, jwt.ErrTokenSignatureInvalid):
		return errSignature
	case errors.Is(err, jwt.ErrTokenMalformed):
		return fmt.Errorf("%w: %v", errMalformedJWT, err)
	case errors.Is(err, jwt.ErrTokenInvalidIssuer):
		return errIssuerMismatch
	case errors.Is(err, jwt.ErrTokenInvalidAudience):
		return errAudienceMismatch
	case errors.Is(err, jwt.ErrTokenRequiredClaimMissing):
		// Library doesn't tell us WHICH required claim; we
		// re-check below. For now surface as signature invalid
		// so callers don't trust a malformed envelope.
		return errSignature
	case errors.Is(err, jwt.ErrTokenInvalidClaims):
		// Library's catch-all for claims that fail semantic
		// validation (e.g. WithIssuer saw a non-string iss). Map
		// to issuer mismatch since the dominant cause is a
		// missing/malformed iss or aud; the post-parse layer
		// re-checks each field with our typed errors.
		return errSignature
	case errors.Is(err, jwt.ErrTokenUnverifiable):
		// KeyFunc rejected the key (e.g. unknown kid in Phase 2).
		return errSignature
	default:
		return fmt.Errorf("%w: %v", ErrInvalidClaims, err)
	}
}

// MintClaims produces a signed compact JWS from a Claims payload using
// github.com/golang-jwt/jwt/v5. It exists for tests and for the Phase 1
// core-minted JWT issuer; production code that mints tokens can use the
// same library directly via this helper to keep the wire format consistent
// across the codebase.
//
// kid is required so the validator can dispatch (Phase 2) but a
// non-empty placeholder is accepted in Phase 1.
//
// TWO SIGNING PATHS, selected by transit (TKT-289a / ADR-037):
//
//   - transit != nil — OpenBao Transit asymmetric signing (RS256) with a
//     non-exportable platform key. The signing call, the kid → key mapping
//     and the Transit wire shapes live in mint.go (mintClaimsTransit); an
//     unmapped kid or an unreachable Transit fails the mint — there is no
//     downgrade to HS256 on this path.
//   - transit == nil — the Phase 1 HS256 path over secret. This is the
//     wave-1 mechanism ADR-037 replaces; it survives only for callers that
//     wire no Transit client (hermetic tests, and the dev boot fallback —
//     production refuses to boot without CSPRNG_MINT_TRANSIT=1).
//
// The function intentionally does NOT validate the claim fields:
// the validator is the single source of truth for what makes a
// claim acceptable (rbac-rls.md §2.4 deny-by-default). Tests use
// MintClaims to round-trip partially-formed claims so each denial
// path can be exercised end-to-end. A production caller that
// mints real tokens should validate the Claims struct before
// calling MintClaims.
func MintClaims(c Claims, secret []byte, transit *openbao.TransitClient) (string, error) {
	// Transit path: asymmetric signing via OpenBao.
	if transit != nil {
		return mintClaimsTransit(c, transit)
	}

	if len(secret) == 0 {
		return "", errors.New("authz: cannot mint: empty secret")
	}

	// jwt/v5 RegisteredClaims uses *jwt.NumericDate for time
	// fields. Convert our int64 Unix-seconds to that form.
	parsed := toJWT(c)
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, parsed)
	if c.Kid != "" {
		tok.Header["kid"] = c.Kid
	}
	return tok.SignedString(secret)
}

// ---------------------------------------------------------------------------
// Issuer allowlist + multi-kid dispatch (TKT-070 Phase 1, Repair R5)
// ---------------------------------------------------------------------------
// Issuer allowlist + multi-kid dispatch (TKT-070 Phase 1, Repair R5)
// ---------------------------------------------------------------------------

// IssuerAllowed reports whether issuer appears in the allowlist
// (auth.md §1 "Issuer allowlist plus kid rotation"). An empty
// allowlist — or an empty issuer — denies (fail-closed), so a
// misconfigured validator trusts nothing rather than everything.
// The comparison is exact-match; issuers are opaque identifiers,
// never user input, so no canonicalisation applies.
func IssuerAllowed(issuer string, allowlist []string) bool {
	if issuer == "" {
		return false
	}
	for _, a := range allowlist {
		if issuer == a {
			return true
		}
	}
	return false
}

// KeyFuncForSecrets builds the kid-dispatch key function over the
// secrets map (kid → HMAC secret). Unknown or empty kids return an
// error (fail-closed): rotation adds entries by configuration, and
// a retired kid denies rather than falling back to a default key.
// An empty map denies every lookup. Wire the result into
// ValidateConfig.KeyFunc (Phase 1 HS256) — Phase 2 swaps the map
// values for RS256 keys without changing call sites.
func KeyFuncForSecrets(secrets map[string][]byte) func(kid string) (any, error) {
	return func(kid string) (any, error) {
		if kid == "" {
			return nil, errors.New("authz: unknown kid")
		}
		s, ok := secrets[kid]
		if !ok || len(s) == 0 {
			return nil, fmt.Errorf("authz: unknown kid %q", kid)
		}
		return s, nil
	}
}
