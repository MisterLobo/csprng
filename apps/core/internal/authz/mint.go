package authz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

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

// InterimAccessTTL is the Phase 1 short access lifetime for
// Core-minted JWTs (auth.md §1 "Short access lifetime").
//
// INTERIM pending ADR-017 measurement rule: the ticket mandates a
// short lifetime now while ADR-017 owns final lifetimes, audience
// values, and rotation windows (auth.md §6). The value lives in one
// named constant — never inline literals — so the measurement rule
// can replace it without touching call sites; MintConfig.TTL
// overrides it per call (tests pin short windows through it).
const InterimAccessTTL = time.Hour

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
// InterimAccessTTL when non-positive; Now falls back to time.Now
// when nil.
//
// Secret and Keys are mutually exclusive key sources: when Keys is
// non-empty the signing key is Keys[Kid] (fail-closed on unknown
// kid); otherwise Secret is used. Keys is the rotation-ready path —
// adding a kid needs configuration only.
type MintConfig struct {
	Issuer   string
	Audience string
	Kid      string
	Secret   []byte
	Keys     map[string][]byte
	TTL      time.Duration
	Now      func() time.Time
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
	var secret []byte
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
	ttl := cfg.TTL
	if ttl <= 0 {
		ttl = InterimAccessTTL
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	n := now()
	c := Claims{
		Subject:  sub,
		TenantID: tenantID,
		Roles:    append([]string(nil), roles...),
		Audience: []string{audience},
		Issuer:   issuer,
		Expiry:   n.Add(ttl).Unix(),
		IssuedAt: n.Unix(),
		Kid:      kid,
	}
	return MintClaims(c, secret)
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
// validated assertion sub plus a membership lookup (Repair R3). It
// takes ONLY the sub — there is no tenant/roles input to copy from,
// which is what makes "NEVER copied from the assertion" structural
// rather than conventional.
//
// Subject shape (TKT-100): the sub is EITHER a platform UUID
// (parsed directly) OR an email identity (resolved to the platform
// UUID through MembershipRepository.LookupUserIDByEmail under the
// NormalizeEmail rule). Unknown emails deny with ErrNoTenancy —
// the dummy path, indistinguishable from an unknown UUID subject.
// The minted token always carries the resolved UUID, never the raw
// email (see MintForAssertion).
//
// Rules: B1 platform admins (via IsB1Admin) mint with no tenant_id
// and the single B1 role. Otherwise the active memberships select
// the tenant deterministically (lexicographically smallest tenant
// UUID) with its roles sorted; no memberships (or a lookup error)
// denies. A nil repository denies — the exchange endpoint requires a
// repo by construction.
func DeriveTenancy(ctx context.Context, sub string, repo MembershipRepository) (string, []string, error) {
	if sub == "" {
		return "", nil, fmt.Errorf("%w: missing sub", ErrNoTenancy)
	}
	uid, err := resolveSubjectUID(ctx, sub, repo)
	if err != nil {
		return "", nil, err
	}
	return deriveTenancyForUID(ctx, uid, repo)
}

// deriveTenancyForUID is the UUID-keyed tenancy core shared by
// DeriveTenancy (sub in) and MintForAssertion (resolved UID in
// hand): B1 check, membership read, deterministic tenant pick. It
// takes a UUID so the email→UUID resolution happens exactly once
// per exchange, not once per layer.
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
	if len(byTenant) == 0 {
		return "", nil, ErrNoTenancy
	}
	tenants := make([]string, 0, len(byTenant))
	for t := range byTenant {
		tenants = append(tenants, t)
	}
	sort.Strings(tenants)
	chosen := tenants[0]
	roles := byTenant[chosen]
	sort.Slice(roles, func(i, j int) bool { return roles[i] < roles[j] })
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = string(r)
	}
	return chosen, out, nil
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
	a, err := ValidateAssertion(rawAssertion, ex)
	if err != nil {
		return "", nil, err
	}
	return MintForAssertion(ctx, a, mint, repo)
}

// ---------------------------------------------------------------------------
// TTL-bound in-memory denylist + assertion jti single-use tracker
// ---------------------------------------------------------------------------

// TokenFingerprint returns the hex SHA-256 of the raw token. It is
// the log-safe token identifier: fingerprints appear in logs while
// raw tokens never do.
func TokenFingerprint(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Denylist is the TTL-bound in-memory revocation set (auth.md §1:
// entries live at most as long as the access lifetime they cancel).
// Keys are token fingerprints (raw tokens are never stored); values
// are the token's own expiry so entries die with the lifetime they
// cancel — the bound is structural, notTimer-based. All methods are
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

// Revoke records the raw token as revoked until expiryUnix. Tokens
// already past expiry are not stored (they are already dead);
// entries whose lifetime passed are purged lazily on read.
func (d *Denylist) Revoke(raw string, expiryUnix int64) {
	if d == nil || raw == "" {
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
	d.entries[TokenFingerprint(raw)] = expiryUnix
}

// IsRevoked reports whether the raw token is currently denied. It
// purges the entry when its lifetime has passed (TTL bound), so a
// revoked-then-expired token reads as not-revoked — correct, because
// expiry already denies it.
func (d *Denylist) IsRevoked(raw string) bool {
	if d == nil || raw == "" {
		return false
	}
	now := d.now
	if now == nil {
		now = time.Now
	}
	fp := TokenFingerprint(raw)
	d.mu.Lock()
	defer d.mu.Unlock()
	exp, ok := d.entries[fp]
	if !ok {
		return false
	}
	if now().Unix() >= exp {
		delete(d.entries, fp)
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
	for fp, exp := range d.entries {
		if cur >= exp {
			delete(d.entries, fp)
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
