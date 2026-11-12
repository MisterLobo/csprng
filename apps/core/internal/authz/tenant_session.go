package authz

// TKT-352b — core-side tenant-assertion verifier (ADR-041 D3 item 3).
//
// This is the core half of the tenant-admin journey transport: an
// ops-minted, session-bound, single-purpose assertion travels to core
// as a short-lived HS256 JWT (TKT-352a mint site). This file VERIFIES
// it. It authorizes nothing beyond "is this a well-formed assertion
// from the pinned issuer for the tenant class it names" — the
// tid/slug echo and the membership check live in the journey handlers
// (journey_grpc.go) before any domain call runs.
//
// Wire profile (pinned by TKT-352b; minted by TKT-352a):
//
//   - alg HS256 only, JOSE header kid pinned to TenantSessionKid.
//   - claims: purpose "csprng.tenant-admin" (body-pinned literal),
//     aud/iss (single-entry allowlists — the env can re-pin neither to
//     a foreign value; the issuer pin is body-fixed at
//     DefaultTenantSessionIssuer), sub (anchor email, NormalizeEmail
//     folded — subject.go:74), tid (tenant channel UUID),
//     tenant_slug, role, iat, exp, jti.
//   - exp - iat > MaxTTLSeconds rejects at parse; MaxTTLSeconds is
//     env-clamped at ≤ 300 and anything else fails config validation
//     closed (never silently clamped).
//
// Reason vocabulary (pinned by TKT-352b): every failure here is a
// token-level failure → the gRPC boundary maps it to
// codes.Unauthenticated (operations map that to 401). A verifier
// MISCONFIGURATION (unset secret, foreign issuer pin, garbage TTL env)
// is OUR fault, not a credential verdict, and is deliberately OUTSIDE
// the ErrInvalidTenantSession tree: ErrTenantSessionUnavailable →
// codes.Unavailable → 502 at the ops edge (the bootstrap verifier's
// ErrBootstrapUnavailable precedent — a probe must not read our outage
// as a bad credential).

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TenantSessionPurpose is the `purpose` claim value every tenant-admin
// assertion carries. Body-pinned: a token whose purpose is padded or
// mixed-case never validates.
const TenantSessionPurpose = "csprng.tenant-admin"

// TenantSessionKid is the pinned JOSE header `kid` for v1 HS256
// assertions. Rotation (accept two live kid values across a window,
// then retire the previous one) is a follow-up per the ticket's kid
// rotation note; v1 verifies exactly this one.
const TenantSessionKid = "csprng-ops-v1"

const (
	// DefaultTenantSessionIssuer is the single-pinned `iss` (ADR-041
	// D3 item 3 / TKT-352b). Any other issuer — including an
	// env-renamed one — fails closed at config-validation time.
	DefaultTenantSessionIssuer = "csprng-ops"
	// DefaultTenantSessionAudience is the dedicated journey audience.
	// Distinct from the core audience by construction (the same
	// separation the bootstrap credential's dedicated aud keeps).
	DefaultTenantSessionAudience = "tenant-admin-journey"
	// DefaultTenantSessionMaxTTLSeconds is the default lifetime bound
	// (exp - iat). Callers may pin a lower value via env; higher is
	// refused, never silently clamped.
	DefaultTenantSessionMaxTTLSeconds int64 = 180
	// MaxTenantSessionTTLSeconds is the hard ceiling the env knob may
	// select. 300 s is the ADR-041 audience-horizon bound.
	MaxTenantSessionTTLSeconds int64 = 300
)

// Env pins for the tenant-admin assertion verifier.
const (
	EnvTenantAdminAssertionSecret     = "CSPRNG_TENANT_ADMIN_ASSERTION_SECRET"
	EnvTenantAdminAssertionIssuer     = "CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER"
	EnvTenantAdminAssertionAudience   = "CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE"
	EnvTenantAdminAssertionTTLSeconds = "CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS"
)

// TenantSessionConfig configures assertion verification. Secret is the
// shared HS256 key the ops mint signs with; Issuer/Audience are the
// single-entry allowlists; MaxTTLSeconds bounds exp - iat.
type TenantSessionConfig struct {
	Secret        []byte
	Issuer        string
	Audience      string
	MaxTTLSeconds int64
}

// ErrTenantSessionUnavailable reports verifier misconfiguration (no
// secret, a foreign issuer pin, an unparseable/over-ceiling TTL env).
// Deliberately OUTSIDE the ErrInvalidTenantSession tree so the gRPC
// boundary maps it to codes.Unavailable, not Unauthenticated.
var ErrTenantSessionUnavailable = errors.New("authz: tenant session verification unavailable")

// ErrInvalidTenantSession is the sentinel for every token-level
// denial. Callers test via errors.Is.
var ErrInvalidTenantSession = errors.New("authz: invalid tenant session assertion")

var (
	errTenantSessionMalformed = fmt.Errorf("%w: malformed assertion", ErrInvalidTenantSession)
	errTenantSessionSig       = fmt.Errorf("%w: signature invalid", ErrInvalidTenantSession)
	errTenantSessionIssuer    = fmt.Errorf("%w: untrusted iss", ErrInvalidTenantSession)
	errTenantSessionAudience  = fmt.Errorf("%w: aud does not match expected", ErrInvalidTenantSession)
	errTenantSessionPurpose   = fmt.Errorf("%w: wrong purpose", ErrInvalidTenantSession)
	errTenantSessionSubject   = fmt.Errorf("%w: sub is not a normalized anchor email", ErrInvalidTenantSession)
	errTenantSessionTid       = fmt.Errorf("%w: tid is not a channel UUID", ErrInvalidTenantSession)
	errTenantSessionTenant    = fmt.Errorf("%w: missing tenant_slug", ErrInvalidTenantSession)
	errTenantSessionRole      = fmt.Errorf("%w: missing role", ErrInvalidTenantSession)
	errTenantSessionIat       = fmt.Errorf("%w: missing iat", ErrInvalidTenantSession)
	errTenantSessionJTI       = fmt.Errorf("%w: missing jti", ErrInvalidTenantSession)
	errTenantSessionExpiry    = fmt.Errorf("%w: assertion expired", ErrInvalidTenantSession)
	errTenantSessionTTL       = fmt.Errorf("%w: assertion lives longer than the allowed bound", ErrInvalidTenantSession)
)

// TenantSessionConfigFromEnv builds the verifier config from the
// environment, fail-closed:
//
//   - CSPRNG_TENANT_ADMIN_ASSERTION_SECRET — required, no default;
//     unset/blank refuses to verify anything.
//   - CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER — default "csprng-ops";
//     anything else (including an env-renamed pin) is refused, never
//     silently adopted. Single-entry allowlist.
//   - CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE — default
//     "tenant-admin-journey".
//   - CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS — default 180; a value
//     > 300 is refused at validate time (never silently clamped), as is
//     a non-numeric or non-positive value.
func TenantSessionConfigFromEnv() (TenantSessionConfig, error) {
	cfg := TenantSessionConfig{
		Issuer:        DefaultTenantSessionIssuer,
		Audience:      DefaultTenantSessionAudience,
		MaxTTLSeconds: DefaultTenantSessionMaxTTLSeconds,
	}
	secret := strings.TrimSpace(os.Getenv(EnvTenantAdminAssertionSecret))
	if secret == "" {
		return TenantSessionConfig{}, fmt.Errorf("%w: %s is unset", ErrTenantSessionUnavailable, EnvTenantAdminAssertionSecret)
	}
	cfg.Secret = []byte(secret)
	if iss := strings.TrimSpace(os.Getenv(EnvTenantAdminAssertionIssuer)); iss != "" {
		if iss != DefaultTenantSessionIssuer {
			return TenantSessionConfig{}, fmt.Errorf("%w: %s names a foreign issuer %q (single-pin allowlist)", ErrTenantSessionUnavailable, EnvTenantAdminAssertionIssuer, iss)
		}
	}
	if aud := strings.TrimSpace(os.Getenv(EnvTenantAdminAssertionAudience)); aud != "" {
		cfg.Audience = aud
	}
	if raw := strings.TrimSpace(os.Getenv(EnvTenantAdminAssertionTTLSeconds)); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			return TenantSessionConfig{}, fmt.Errorf("%w: %s=%q is not a positive integer", ErrTenantSessionUnavailable, EnvTenantAdminAssertionTTLSeconds, raw)
		}
		if n > MaxTenantSessionTTLSeconds {
			return TenantSessionConfig{}, fmt.Errorf("%w: %s=%d exceeds the %ds ceiling (refused, never clamped)", ErrTenantSessionUnavailable, EnvTenantAdminAssertionTTLSeconds, n, MaxTenantSessionTTLSeconds)
		}
		cfg.MaxTTLSeconds = n
	}
	return cfg, nil
}

// tenantJWTClaims is the jwt/v5 mirror of the pinned assertion profile.
// Every claim is REQUIRED at parse: a missing field rejects.
type tenantJWTClaims struct {
	Subject    string           `json:"sub"`
	Purpose    string           `json:"purpose"`
	Audience   jwt.ClaimStrings `json:"aud"`
	Issuer     string           `json:"iss"`
	TenantID   string           `json:"tid"`
	TenantSlug string           `json:"tenant_slug"`
	Role       string           `json:"role"`
	Expiry     int64            `json:"exp"`
	IssuedAt   int64            `json:"iat"`
	JTI        string           `json:"jti"`
}

// GetExpirationTime implements jwt.Claims.
func (c tenantJWTClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	if c.Expiry == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(c.Expiry, 0)), nil
}

// GetIssuedAt implements jwt.Claims.
func (c tenantJWTClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	if c.IssuedAt == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(c.IssuedAt, 0)), nil
}

// GetNotBefore returns nil — assertions carry no `nbf`.
func (c tenantJWTClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }

// GetIssuer implements jwt.Claims.
func (c tenantJWTClaims) GetIssuer() (string, error) { return c.Issuer, nil }

// GetSubject implements jwt.Claims.
func (c tenantJWTClaims) GetSubject() (string, error) { return c.Subject, nil }

// GetAudience implements jwt.Claims.
func (c tenantJWTClaims) GetAudience() (jwt.ClaimStrings, error) { return c.Audience, nil }

// TenantSession is the validated assertion: the anchor email (Subject,
// NormalizeEmail-folded), the tenant channel UUID (TID), the bound
// slug, the role class, and the issuance facts. Authorization decisions
// beyond token validity (tid/slug echo, membership) are the handlers'
// job.
type TenantSession struct {
	Subject    string
	TID        uuid.UUID
	TenantSlug string
	Role       string
	JTI        string
	Expiry     int64
	IssuedAt   int64
}

// ValidateTenantSession parses and verifies the raw assertion
// (HS256, pinned kid, pinned purpose and allowlists) and returns the
// session. Env misconfiguration fails closed with
// ErrTenantSessionUnavailable; every credential-level failure maps to
// ErrInvalidTenantSession (the gRPC boundary → codes.Unauthenticated).
func ValidateTenantSession(token string) (*TenantSession, error) {
	cfg, err := TenantSessionConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return validateTenantSession(token, cfg, time.Now)
}

// validateTenantSession is the env-free core (tests drive it directly
// with a pinned clock).
func validateTenantSession(token string, cfg TenantSessionConfig, now func() time.Time) (*TenantSession, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errTenantSessionMalformed
	}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(cfg.Audience),
		jwt.WithIssuer(cfg.Issuer),
	}
	keyFunc := func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid != TenantSessionKid {
			return nil, fmt.Errorf("authz: unknown kid %q", kid)
		}
		if len(cfg.Secret) == 0 {
			return nil, errors.New("authz: no assertion secret configured")
		}
		return cfg.Secret, nil
	}

	var parsed tenantJWTClaims
	tok, err := jwt.ParseWithClaims(token, &parsed, keyFunc, opts...)
	if err != nil {
		return nil, classifyTenantSessionError(err)
	}
	if !tok.Valid {
		return nil, errTenantSessionSig
	}

	if err := validateTenantSessionClaims(cfg, &parsed, now()); err != nil {
		return nil, err
	}
	tid, err := uuid.Parse(parsed.TenantID)
	if err != nil || tid == uuid.Nil {
		return nil, errTenantSessionTid
	}
	return &TenantSession{
		Subject:    parsed.Subject,
		TID:        tid,
		TenantSlug: parsed.TenantSlug,
		Role:       parsed.Role,
		JTI:        parsed.JTI,
		Expiry:     parsed.Expiry,
		IssuedAt:   parsed.IssuedAt,
	}, nil
}

// validateTenantSessionClaims is the post-parse façade (package-private
// so the table tests stay table-driven): purpose/issuance/tid/slug/role
// and the exp-iat bound. Signature and time parsing already happened —
// this is the part jwt/v5 cannot express.
func validateTenantSessionClaims(cfg TenantSessionConfig, claims *tenantJWTClaims, now time.Time) error {
	// Purpose is the structural separator from Core JWTs: an exact,
	// never-padded literal match only.
	if claims.Purpose != TenantSessionPurpose {
		return errTenantSessionPurpose
	}
	// sub: the anchor email, NormalizeEmail-folded (subject.go:74 —
	// fold-and-lowercase, the same rule the invitation pipeline's
	// blind-index tag uses). A sub that is not already folded is
	// denied rather than re-folded: the mint is the fold authority,
	// and accepting unfolded forms widens the accept set.
	if claims.Subject == "" || NormalizeEmail(claims.Subject) != claims.Subject || !strings.Contains(claims.Subject, "@") {
		return errTenantSessionSubject
	}
	if claims.TenantID == "" {
		return errTenantSessionTid
	}
	if claims.TenantSlug == "" {
		return errTenantSessionTenant
	}
	if claims.Role == "" {
		return errTenantSessionRole
	}
	if claims.IssuedAt == 0 {
		return errTenantSessionIat
	}
	if claims.Expiry == 0 {
		return errTenantSessionExpiry
	}
	if claims.JTI == "" {
		return errTenantSessionJTI
	}
	if claims.Expiry <= claims.IssuedAt {
		return errTenantSessionTTL
	}
	if claims.Expiry-claims.IssuedAt > cfg.MaxTTLSeconds {
		return errTenantSessionTTL
	}
	// Defensive re-check: jwt already enforced exp > now (no leeway),
	// but the facade must hold on its own when driven directly from a
	// table test with a pinned clock.
	if !now.Before(time.Unix(claims.Expiry, 0)) {
		return errTenantSessionExpiry
	}
	return nil
}

// classifyTenantSessionError maps jwt/v5 errors onto the assertion's
// typed errors so the dedicated path never leaks library internals.
func classifyTenantSessionError(err error) error {
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return errTenantSessionExpiry
	case errors.Is(err, jwt.ErrTokenSignatureInvalid):
		return errTenantSessionSig
	case errors.Is(err, jwt.ErrTokenMalformed):
		return fmt.Errorf("%w: %v", errTenantSessionMalformed, err)
	case errors.Is(err, jwt.ErrTokenInvalidIssuer):
		return errTenantSessionIssuer
	case errors.Is(err, jwt.ErrTokenInvalidAudience):
		return errTenantSessionAudience
	case errors.Is(err, jwt.ErrTokenRequiredClaimMissing):
		return errTenantSessionSig
	case errors.Is(err, jwt.ErrTokenInvalidClaims):
		return errTenantSessionSig
	case errors.Is(err, jwt.ErrTokenUnverifiable):
		// KeyFunc rejected the key (unknown kid / no secret).
		return errTenantSessionSig
	default:
		return fmt.Errorf("%w: %v", ErrInvalidTenantSession, err)
	}
}
