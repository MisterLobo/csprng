package authz

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/openbao"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Bootstrap registration-session credential (TKT-080, spec TKT-070
// 2026-09-12 "Bootstrap pick: limited registration-session token").
//
// A freshly-registered user holds no membership, so DeriveTenancy
// denies them (no-membership-deny) and ValidateClaims denies
// empty-roles tokens — leaving wizard T1 (POST /v1/tenants per the
// TKT-049 frozen contract) with no authorizer. This file mints the
// picked alternative: a purpose-bound registration-session token
// that authorizes the tenant-create plus own-row wizard ops until
// the SeedOrgAdmin membership seeds, then is revoked.
//
// Separation (why a missed roles-check can never promote it):
//
//   - Dedicated `aud` (DefaultBootstrapAudience, never the Core
//     aud) enforced on BOTH paths: ValidateClaims denies bootstrap
//     tokens (aud mismatch + missing roles), and
//     ValidateBootstrapCredential denies Core JWTs (missing/wrong
//     purpose).
//   - Dedicated validation path: this file only. Never
//     ValidateClaims, never DeriveTenancy; ExchangeAssertion keeps
//     its generic denial untouched (no-membership
//     indistinguishability pinned by its own test).
//   - `jti` binds to exactly one tenants.id at first create
//     success (BootstrapRegistry.BindTenant) and revokes when the
//     SeedOrgAdmin membership seeds (RevokeSubject, called from the
//     provision.SeedRequest path via NotifyOrgAdminSeeded).
//
// The wire envelope is an HS256 JWT (kid-dispatched, allowlisted)
// mirroring the Phase 1 Core mint mechanics — but with a disjoint
// claim profile (sub + purpose + aud + exp + iat + jti + roles;
// NO tenant_id), so the two credentials are never confusable. The
// purpose-bound `roles` claim (TKT-384) carries exactly the stamped
// b1.platform_admin capability; it is NOT a Core JWT roles grant — the
// dedicated purpose/aud separation still denies this token on every
// Core auth path, and journey.Service scopes it to the bound row.

// BootstrapPurposeTenantBootstrap is the `purpose` claim value
// carried by every bootstrap registration-session credential. The
// dedicated validation path requires exactly this value; Core JWTs
// carry no purpose and are denied.
const BootstrapPurposeTenantBootstrap = "tenant-bootstrap"

// BootstrapSessionTTL is the registration-session lifetime.
//
// INTERIM pending ADR-017 value ratification (values OPEN, review
// expiry 2026-10-12): the TKT-070 follow-up spec mandates a short
// exp without fixing the value. The lifetime lives in one named
// constant — never inline literals — so the ratified value
// replaces it without touching call sites; BootstrapConfig.TTL
// overrides it per call (tests pin short windows through it).
//
// PROD DEFAULT. It stays the fail-closed fallback everywhere:
// BootstrapConfig.resolveTTL, BootstrapRegistry.sessionTTL, and
// the CSPRNG_BOOTSTRAP_SESSION_TTL env parse all fall back to it.
// Dev extends the lifetime via that env knob (dev.sh exports
// 8760h ≈ 1y); production never sets the knob, so the 30m default
// stands without any code branch on environment.
const BootstrapSessionTTL = 30 * time.Minute

// Bootstrap credential mint defaults. Issuer mirrors the Core
// issuer (Core mints this credential); audience and kid are
// dedicated so the credential is never confusable with a Core JWT.
const (
	// DefaultBootstrapAudience is the `aud` bootstrap credentials
	// carry and the dedicated path enforces. Distinct from
	// DefaultCoreAudience by construction.
	DefaultBootstrapAudience = "csprng-bootstrap"
	// DefaultBootstrapKid is the `kid` header for Phase 1 HS256
	// bootstrap minting.
	DefaultBootstrapKid = "bootstrap-phase1-hs256"
)

// BootstrapConfig configures bootstrap credential minting and
// validation. Issuer/Audience/Kid fall back to DefaultCoreIssuer /
// DefaultBootstrapAudience / DefaultBootstrapKid when empty; TTL
// falls back to BootstrapSessionTTL when non-positive; Now falls
// back to time.Now when nil.
//
// Secret and Keys are mutually exclusive key sources: when Keys is
// non-empty the signing/verification key is Keys[Kid] (fail-closed
// on unknown kid); otherwise Secret is used.
//
// Transit is the OpenBao client for asymmetric JWT signing (TKT-309).
// When non-nil, MintBootstrapCredential signs via the Transit sign
// endpoint rather than HS256; the caller must ensure the Transit key
// exists at the configured key path before calling (boot wiring does:
// see server.bootMintTransitClient). An armed config needs NO
// Secret/Keys — the key lives in Transit and is never consulted on
// this path — and the kid must be DefaultBootstrapKid because the kid
// selects the Transit key (authz.mintTransitKeyForKid); any other kid
// fails the mint. VerificationKeyFunc carries the SPKI PEM lookup
// for ValidateBootstrapCredential's RS256 verification, sourced from
// the TKT-289b seam (ReadPubKeyFromValkey, core:pubkey-bootstrap);
// HS256 verification falls back to Secret/Keys only for legacy tokens
// minted before the asymmetric mint landed.
type BootstrapConfig struct {
	Issuer   string
	Audience string
	Kid      string
	Secret   []byte
	Keys     map[string][]byte
	TTL      time.Duration
	Now      func() time.Time
	Leeway   time.Duration
	Transit  *openbao.TransitClient
	// VerificationKeyFunc returns the verification key for the
	// credential's `kid` header, used by ValidateBootstrapCredential
	// for RS256 tokens when the Transit asymmetric path is armed
	// (TKT-289b seam). It defaults to the production SPKI/Valkey
	// KeyFunc when set by server wiring.
	VerificationKeyFunc func(kid string) (any, error)
}

func (c BootstrapConfig) resolveIssuer() string {
	if c.Issuer != "" {
		return c.Issuer
	}
	return DefaultCoreIssuer
}

func (c BootstrapConfig) resolveAudience() string {
	if c.Audience != "" {
		return c.Audience
	}
	return DefaultBootstrapAudience
}

func (c BootstrapConfig) resolveKid() string {
	if c.Kid != "" {
		return c.Kid
	}
	return DefaultBootstrapKid
}

func (c BootstrapConfig) resolveTTL() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return BootstrapSessionTTL
}

func (c BootstrapConfig) resolveNow() func() time.Time {
	if c.Now != nil {
		return c.Now
	}
	return time.Now
}

// bootstrapSigningKey selects the mint key for kid (fail-closed on
// unknown kid when Keys is set).
func (c BootstrapConfig) bootstrapSigningKey(kid string) ([]byte, error) {
	if len(c.Keys) > 0 {
		s, ok := c.Keys[kid]
		if !ok || len(s) == 0 {
			return nil, fmt.Errorf("%w: no signing key for kid %q", ErrBootstrapUnavailable, kid)
		}
		return s, nil
	}
	if len(c.Secret) == 0 {
		return nil, fmt.Errorf("%w: no signing key configured", ErrBootstrapUnavailable)
	}
	return c.Secret, nil
}

// bootstrapKeyFunc builds the validation key function (kid
// dispatch when Keys is set, fixed secret otherwise).
func (c BootstrapConfig) bootstrapKeyFunc() func(kid string) (any, error) {
	if len(c.Keys) > 0 {
		return KeyFuncForSecrets(c.Keys)
	}
	secret := c.Secret
	return func(_ string) (any, error) {
		if len(secret) == 0 {
			return nil, errors.New("authz: unknown kid")
		}
		return secret, nil
	}
}

// bootstrapJWTClaims is the jwt/v5 mirror of the bootstrap
// credential profile: sub + purpose + aud + iss + exp + iat + jti +
// roles. Deliberately NO tenant_id. TKT-384 adds the purpose-bound
// roles claim: the mint stamps exactly b1.platform_admin so the
// capability matrix can discriminate the bootstrap leg at /complete.
// It is NOT a Core JWT grant (the dedicated aud denies it on those
// paths) and the journey service still scopes it to the bound row.
type bootstrapJWTClaims struct {
	Subject  string           `json:"sub"`
	Purpose  string           `json:"purpose"`
	Audience jwt.ClaimStrings `json:"aud,omitempty"`
	Issuer   string           `json:"iss"`
	Expiry   int64            `json:"exp,omitempty"`
	IssuedAt int64            `json:"iat,omitempty"`
	JTI      string           `json:"jti,omitempty"`
	Roles    []string         `json:"roles"`
}

// GetExpirationTime implements jwt.Claims.
func (b bootstrapJWTClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	if b.Expiry == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(b.Expiry, 0)), nil
}

// GetIssuedAt implements jwt.Claims.
func (b bootstrapJWTClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	if b.IssuedAt == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(b.IssuedAt, 0)), nil
}

// GetNotBefore returns nil — bootstrap credentials carry no `nbf`.
func (b bootstrapJWTClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }

// GetIssuer implements jwt.Claims.
func (b bootstrapJWTClaims) GetIssuer() (string, error) { return b.Issuer, nil }

// GetSubject implements jwt.Claims.
func (b bootstrapJWTClaims) GetSubject() (string, error) { return b.Subject, nil }

// GetAudience implements jwt.Claims.
func (b bootstrapJWTClaims) GetAudience() (jwt.ClaimStrings, error) { return b.Audience, nil }

// ErrInvalidBootstrap is the sentinel for every bootstrap
// credential denial. Callers test via errors.Is(err,
// ErrInvalidBootstrap); the typed sub-errors distinguish reasons
// without leaking envelope internals.
var ErrInvalidBootstrap = errors.New("authz: invalid bootstrap credential")

var (
	errBootstrapPurpose   = fmt.Errorf("%w: wrong purpose", ErrInvalidBootstrap)
	errBootstrapAud       = fmt.Errorf("%w: aud does not match expected", ErrInvalidBootstrap)
	errBootstrapIssuer    = fmt.Errorf("%w: untrusted iss", ErrInvalidBootstrap)
	errBootstrapExpired   = fmt.Errorf("%w: credential expired", ErrInvalidBootstrap)
	errBootstrapSubject   = fmt.Errorf("%w: missing sub", ErrInvalidBootstrap)
	errBootstrapJTI       = fmt.Errorf("%w: missing jti", ErrInvalidBootstrap)
	errBootstrapSig       = fmt.Errorf("%w: signature invalid", ErrInvalidBootstrap)
	errBootstrapMalformed = fmt.Errorf("%w: malformed credential", ErrInvalidBootstrap)
	// errBootstrapRoles is returned when the purpose-bound roles claim
	// is missing or names a role outside the closed matrix (TKT-384).
	errBootstrapRoles = fmt.Errorf("%w: invalid roles", ErrInvalidBootstrap)
)

// ErrBootstrapRevoked is returned when a revoked bootstrap
// credential (or one for a revoked subject) is presented.
var ErrBootstrapRevoked = fmt.Errorf("%w: revoked", ErrInvalidBootstrap)

// ErrBootstrapUnavailable reports bootstrap mint
// misconfiguration (no signing key). It is deliberately OUTSIDE
// the ErrInvalidBootstrap tree so the gRPC boundary maps it to
// UNAVAILABLE (our fault) rather than INVALID_ARGUMENT (caller
// fault) — a probe must not mistake one for the other.
var ErrBootstrapUnavailable = errors.New("authz: bootstrap mint unavailable")

// ErrBootstrapBoundElsewhere is returned by BindTenant when the
// jti is already bound to a different tenants.id: one token yields
// at most one wizard row.
var ErrBootstrapBoundElsewhere = errors.New("authz: bootstrap credential already bound to another tenant")

// ErrBootstrapBindUnavailable is returned by BindTenant when the
// binding cannot be persisted to the durable store. It is
// deliberately OUTSIDE the ErrInvalidBootstrap tree (like
// ErrBootstrapUnavailable) so callers map it to availability
// (503) rather than caller-fault (403/400): a create must not
// succeed leaving a founder whose subsequent own-row PATCH denies.
var ErrBootstrapBindUnavailable = errors.New("authz: bootstrap binding unavailable")

// MintBootstrapCredential mints a registration-session credential
// for sub (the freshly-registered user id) and returns the compact
// token plus its `jti`.
//
// The mint is shape-only by design: it consults NO repository. A
// repo-backed "user exists" check here would fork the denial path
// between tenantless-but-registered and unknown subs — the same
// enumeration oracle the TKT-070 pick avoids by keeping
// ExchangeAssertion's generic denial untouched. Confinement comes
// from the credential's own shape (purpose + dedicated aud +
// short TTL + jti), the single-use tenant binding at first create,
// and revocation when SeedOrgAdmin seeds.
func MintBootstrapCredential(sub string, cfg BootstrapConfig) (token, jti string, err error) {
	if sub == "" {
		return "", "", fmt.Errorf("%w: missing sub", ErrInvalidBootstrap)
	}
	if _, err := uuid.Parse(sub); err != nil {
		return "", "", fmt.Errorf("%w: sub is not a UUID", ErrInvalidBootstrap)
	}
	issuer := cfg.resolveIssuer()
	audience := cfg.resolveAudience()
	kid := cfg.resolveKid()
	ttl := cfg.resolveTTL()
	n := cfg.resolveNow()()
	bc := bootstrapJWTClaims{
		Subject:  sub,
		Purpose:  BootstrapPurposeTenantBootstrap,
		Audience: jwt.ClaimStrings([]string{audience}),
		Issuer:   issuer,
		Expiry:   n.Add(ttl).Unix(),
		IssuedAt: n.Unix(),
		JTI:      uuid.NewString(),
		// TKT-384: the bootstrap credential's capability label for
		// the SaaS/B1 provisioning leg. The operator process grants
		// the founder's b1_admins row before minting (recorded as a
		// process invariant in the TKT-384 Decision log); this mint
		// path's trust boundary is unchanged — still shape-only, no
		// repository consult. The role is scoped by the dedicated
		// purpose/aud and the jti↔tenant binding, never a global grant.
		Roles: []string{string(RoleB1PlatformAdmin)},
	}
	// The signing key is resolved ONLY for the HS256 path: when a Transit
	// client is wired (TKT-309) the secret is never consulted — Transit
	// holds the key — so an armed mint config needs no symmetric material
	// at all. Requiring one here would force the armed path to keep holding
	// the HS256 secret the migration exists to remove.
	if cfg.Transit != nil {
		raw, err := mintBootstrapTransit(bc, kid, cfg.Transit)
		if err != nil {
			return "", "", err
		}
		return raw, bc.JTI, nil
	}
	secret, err := cfg.bootstrapSigningKey(kid)
	if err != nil {
		return "", "", err
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, bc)
	tok.Header["kid"] = kid
	raw, err := tok.SignedString(secret)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrBootstrapUnavailable, err)
	}
	return raw, bc.JTI, nil
}

// mintBootstrapTransit signs bc via OpenBao Transit's sign endpoint and
// returns a compact JWS. The signing input (base64url header + "." +
// base64url payload) is built here, exactly as a JWS defines it, and
// handed to Transit to sign — Transit returns a signature, never key
// material. This mirrors mintClaimsTransit (mint.go) for the bootstrap
// claim profile, which carries purpose instead of tenant_id/roles.
//
// Fail-closed on every step: an unmapped kid, a marshal failure, a
// transport error, an empty response, a missing signature, or a signature
// whose envelope is not Transit's documented shape all return
// ErrBootstrapUnavailable. There is no fallback to HS256 — a
// Transit-configured mint that cannot reach Transit must fail rather
// than silently downgrade.
func mintBootstrapTransit(bc bootstrapJWTClaims, kid string, transit *openbao.TransitClient) (string, error) {
	signPath, err := mintTransitSignPath(kid)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBootstrapUnavailable, err)
	}

	headerJSON, err := json.Marshal(map[string]interface{}{
		"alg": mintTransitJWSAlg,
		"kid": kid,
	})
	if err != nil {
		return "", fmt.Errorf("%w: marshal jwt header: %v", ErrBootstrapUnavailable, err)
	}
	payloadJSON, err := json.Marshal(bc)
	if err != nil {
		return "", fmt.Errorf("%w: marshal claims: %v", ErrBootstrapUnavailable, err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(payloadJSON)

	// Transit's documented sign contract: `input` is base64-encoded,
	// `hash_algorithm` is sha2-256 and `signature_algorithm` is
	// pkcs1v15 (RS256), pinned exactly as mintClaimsTransit pins them.
	input := map[string]interface{}{
		"input":               base64.StdEncoding.EncodeToString([]byte(signingInput)),
		"hash_algorithm":      mintTransitHashAlgorithm,
		"signature_algorithm": mintTransitSignatureAlgorithm,
	}
	resp, err := transit.Logical().Write(signPath, input)
	if err != nil {
		return "", fmt.Errorf("%w: transit sign %s: %v", ErrBootstrapUnavailable, signPath, err)
	}
	if resp == nil || resp.Data == nil {
		return "", fmt.Errorf("%w: transit sign %s: empty response", ErrBootstrapUnavailable, signPath)
	}
	sig, ok := resp.Data["signature"].(string)
	if !ok || strings.TrimSpace(sig) == "" {
		return "", fmt.Errorf("%w: transit sign %s: no signature in response", ErrBootstrapUnavailable, signPath)
	}
	rawSig, err := decodeTransitSignature(sig)
	if err != nil {
		return "", fmt.Errorf("%w: transit sign %s: %v", ErrBootstrapUnavailable, signPath, err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(rawSig), nil
}

// BootstrapSession is the validated bootstrap credential: the
// actor (Subject), the credential id (JTI), and the tenant it is
// bound to (BoundTenantID — empty until the first POST /v1/tenants
// success binds it). Journey handlers scope acceptance to
// own-row wizard ops via BoundTenantID: unbound sessions may only
// create; bound sessions may only touch the bound row.
type BootstrapSession struct {
	Subject       string
	JTI           string
	BoundTenantID string
	Expiry        int64
	IssuedAt      int64
	// Roles are the typed capabilities parsed from the credential's
	// purpose-bound roles claim (TKT-384). journey.Service reads them
	// through the authz matrix to discriminate the two /complete legs.
	// Empty on a session constructed outside ValidateBootstrapCredential
	// (e.g. in-process callers); such a session denies every capability
	// by default.
	Roles []Role
}

// ValidateBootstrapCredential parses the raw bootstrap credential,
// verifies its signature via kid dispatch (fail-closed), and
// enforces the dedicated profile: purpose, bootstrap audience,
// issuer, expiry, subject, and jti presence. Validation order is
// signature-first so a tampered credential cannot probe semantic
// error strings.
//
// The registry consult (nil-safe) enforces revocation and
// surfaces the tenant binding; a nil registry skips both (the
// signature + profile checks still hold).
func ValidateBootstrapCredential(raw string, cfg BootstrapConfig, reg *BootstrapRegistry) (*BootstrapSession, error) {
	audience := cfg.resolveAudience()
	issuer := cfg.resolveIssuer()

	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"HS256", "RS256"}),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(audience),
		jwt.WithIssuer(issuer),
	}
	if cfg.Leeway != 0 {
		opts = append(opts, jwt.WithLeeway(cfg.Leeway))
	}
	keyFunc := cfg.bootstrapKeyFunc()
	jwtKeyFunc := func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		// RS256 tokens verify locally against the bootstrap public
		// key (SPKI PEM from the TKT-289b Valkey seam, carried on
		// VerificationKeyFunc) — never via Transit, and never via
		// the HS256 secret. An RS256 token with no public key wired
		// fails closed: falling back to the HMAC key would be a
		// key-confusion downgrade.
		if _, ok := t.Method.(*jwt.SigningMethodRSA); ok {
			if cfg.VerificationKeyFunc == nil {
				return nil, errors.New("authz: no bootstrap verification key configured")
			}
			return cfg.VerificationKeyFunc(kid)
		}
		// HS256 is retained only as a legacy verify fallback for
		// tokens minted before the asymmetric mint landed (bounded
		// by the 30m TTL, so the window closes on its own); the
		// mint path never produces HS256 once Transit is armed.
		return keyFunc(kid)
	}

	var parsed bootstrapJWTClaims
	tok, err := jwt.ParseWithClaims(raw, &parsed, jwtKeyFunc, opts...)
	if err != nil {
		return nil, classifyBootstrapError(err)
	}
	if !tok.Valid {
		return nil, fmt.Errorf("%w: token invalid", errBootstrapSig)
	}

	if parsed.Subject == "" {
		return nil, errBootstrapSubject
	}
	if _, err := uuid.Parse(parsed.Subject); err != nil {
		return nil, errBootstrapSubject
	}
	// Purpose is the structural separator from Core JWTs (which
	// carry no purpose): a missing or foreign purpose denies.
	if parsed.Purpose != BootstrapPurposeTenantBootstrap {
		return nil, errBootstrapPurpose
	}
	if parsed.Issuer == "" || parsed.Issuer != issuer {
		return nil, errBootstrapIssuer
	}
	if len(parsed.Audience) == 0 {
		return nil, errBootstrapAud
	}
	found := false
	for _, a := range parsed.Audience {
		if a == audience {
			found = true
			break
		}
	}
	if !found {
		return nil, errBootstrapAud
	}
	if parsed.JTI == "" {
		return nil, errBootstrapJTI
	}
	if parsed.Expiry == 0 {
		return nil, errBootstrapExpired
	}
	now := cfg.resolveNow()
	if now().Add(cfg.Leeway).After(time.Unix(parsed.Expiry, 0)) {
		return nil, errBootstrapExpired
	}
	// TKT-384: the capability claim is mandatory and closed. An empty
	// roles array, or any role outside the seven-role matrix, denies —
	// never default to an implicit grant (deny by default is pinned in
	// the matrix Decision log).
	if len(parsed.Roles) == 0 {
		return nil, errBootstrapRoles
	}
	roles := make([]Role, 0, len(parsed.Roles))
	for _, raw := range parsed.Roles {
		r, err := ParseRole(raw)
		if err != nil {
			return nil, errBootstrapRoles
		}
		roles = append(roles, r)
	}

	sess := &BootstrapSession{
		Subject:  parsed.Subject,
		JTI:      parsed.JTI,
		Expiry:   parsed.Expiry,
		IssuedAt: parsed.IssuedAt,
		Roles:    roles,
	}
	if reg != nil {
		bound, err := reg.lookup(parsed.JTI, parsed.Subject, parsed.IssuedAt)
		if err != nil {
			return nil, err
		}
		sess.BoundTenantID = bound
	}
	return sess, nil
}

// classifyBootstrapError maps jwt/v5 errors onto bootstrap typed
// errors so the dedicated path never leaks library internals.
func classifyBootstrapError(err error) error {
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return errBootstrapExpired
	case errors.Is(err, jwt.ErrTokenSignatureInvalid):
		return errBootstrapSig
	case errors.Is(err, jwt.ErrTokenMalformed):
		return fmt.Errorf("%w: %v", errBootstrapMalformed, err)
	case errors.Is(err, jwt.ErrTokenInvalidIssuer):
		return errBootstrapIssuer
	case errors.Is(err, jwt.ErrTokenInvalidAudience):
		return errBootstrapAud
	case errors.Is(err, jwt.ErrTokenRequiredClaimMissing):
		return errBootstrapSig
	case errors.Is(err, jwt.ErrTokenInvalidClaims):
		return errBootstrapSig
	case errors.Is(err, jwt.ErrTokenUnverifiable):
		// KeyFunc rejected the key (unknown kid).
		return errBootstrapSig
	default:
		return fmt.Errorf("%w: %v", ErrInvalidBootstrap, err)
	}
}

// ---------------------------------------------------------------------------
// BootstrapRegistry — jti↔tenant binding + revocation
// ---------------------------------------------------------------------------
//
// Fit-vs-new-table decision (TKT-080): NEITHER existing structure
// fits. SeenJTIs maps jti→expiry and CONSUMES on first check
// (single-use on validate — replay reject for assertions); a
// bootstrap credential is multi-use across wizard ops until the
// SeedOrgAdmin seed, and needs sub + bound-tenant + revoked state
// per jti, so reusing SeenJTIs would contort its single-use
// semantics. Denylist keys on token fingerprints with no metadata.
// Hence a new TTL-bound in-memory registry in the same idiom
// (mutex-guarded map, lazy expiry purge, entries live at most the
// session lifetime they track).

// bootstrapRecord is one tracked registration session.
type bootstrapRecord struct {
	sub         string
	boundTenant string
	expiry      int64
	revoked     bool
}

// BootstrapRegistry tracks bootstrap registration sessions: jti→
// sub registration at mint, exactly-one tenant binding at first
// create, and revocation at SeedOrgAdmin seed. Unbound entries
// and tombstones are TTL-bound (same shape as the denylist);
// records bound to a tenant are founder FACTS and persist for
// process lifetime (see purgeLocked). All methods are safe for
// concurrent use.
type BootstrapRegistry struct {
	mu sync.Mutex
	db *bun.DB
	// sessions keys by jti (in-memory fallback / cache).
	sessions        map[string]bootstrapRecord
	revokedSubjects map[string]int64
	// Now is the clock (default time.Now). Exported as a
	// testable seam (repo idiom: journey.Config.Now,
	// BootstrapConfig.Now) so hermetic tests can time-travel
	// past TTL horizons. Set once before serving; never
	// mutate while serving.
	Now func() time.Time
	// SessionTTL is the record lifetime horizon (TKT-088): expiry
	// bumps on bind, unknown-JTI tombstones, and the subject-
	// revocation horizon all derive from it. Zero or negative
	// falls back to BootstrapSessionTTL (the prod default), so a
	// hand-built registry behaves exactly as before. Set once at
	// server wiring from the resolved env knob; never mutate
	// while serving.
	SessionTTL time.Duration
}

// NewBootstrapRegistry returns an empty registry using time.Now.
func NewBootstrapRegistry(db ...*bun.DB) *BootstrapRegistry {
	r := &BootstrapRegistry{
		sessions:        make(map[string]bootstrapRecord),
		revokedSubjects: make(map[string]int64),
		Now:             time.Now,
	}
	if len(db) > 0 && db[0] != nil {
		r.db = db[0]
	}
	return r
}

func (r *BootstrapRegistry) clock() func() time.Time {
	if r == nil || r.Now == nil {
		return time.Now
	}
	return r.Now
}

// sessionTTL resolves the record lifetime horizon: the wired
// SessionTTL when positive, otherwise the prod-default constant.
// Nil-receiver safe (a nil registry resolves the default, and
// every method already nil-checks before using it).
func (r *BootstrapRegistry) sessionTTL() time.Duration {
	if r != nil && r.SessionTTL > 0 {
		return r.SessionTTL
	}
	return BootstrapSessionTTL
}

// UpsertBootstrapSessionSQL is the single write shape for a
// bootstrap session row, shared by BootstrapRegistry.Track (in-server
// mint via AuthService.MintBootstrapCredential) and the operator
// `admin b1 mint-bootstrap` CLI (DB-direct, same table). One carrier:
// drift between the two mint paths is the defect this helper closes.
// $3 empty means "preserve the existing bound_tenant" (Track at mint
// never overwrites a binding); a non-empty $3 is the tenant being
// bound (BindTenant at first create).
const UpsertBootstrapSessionSQL = `INSERT INTO public.bootstrap_sessions (jti, sub, bound_tenant, revoked, expiry)
VALUES ($1, $2, NULLIF($3, ''), false, $4)
ON CONFLICT (jti) DO UPDATE SET
  sub = EXCLUDED.sub,
  bound_tenant = COALESCE(EXCLUDED.bound_tenant, public.bootstrap_sessions.bound_tenant),
  revoked = EXCLUDED.revoked,
  expiry = EXCLUDED.expiry`

// UpsertBootstrapSession writes one row through UpsertBootstrapSessionSQL.
// exec is the caller's Exec seam: *bun.DB supplies
// `db.ExecContext`, the CLI's b1DB (pgx.Conn) supplies `db.Exec`.
// The driver result type is intentionally discarded: the write
// either errors or lands. boundTenant == "" preserves any existing
// binding (mint); a UUID writes it.
func UpsertBootstrapSession(ctx context.Context, exec func(context.Context, string, ...any) (any, error), jti, sub, boundTenant string, expiry int64) error {
	if exec == nil {
		return ErrBootstrapUnavailable
	}
	_, err := exec(ctx, UpsertBootstrapSessionSQL, jti, sub, boundTenant, expiry)
	return err
}

// Track registers jti→sub at mint time so the later binding and
// revocation have a record to act on. Unknown jtis still validate
// by signature (the HMAC is the authority — only Core can mint),
// but only tracked jtis can bind or be individually revoked.
// Expired sessions are not stored (they are already dead).
func (r *BootstrapRegistry) Track(jti, sub string, expiryUnix int64) {
	if r == nil || jti == "" || sub == "" {
		return
	}
	now := r.clock()
	if expiryUnix <= now().Unix() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.sessions[jti]
	if !ok {
		rec = bootstrapRecord{sub: sub, expiry: expiryUnix}
	} else {
		rec.sub = sub
		if expiryUnix > rec.expiry {
			rec.expiry = expiryUnix
		}
	}
	r.sessions[jti] = rec
	if r.db != nil {
		_ = UpsertBootstrapSession(context.Background(),
			func(ctx context.Context, q string, args ...any) (any, error) {
				return r.db.DB.ExecContext(ctx, q, args...)
			},
			jti, sub, "", expiryUnix)
	}
}

// BindTenant binds jti to exactly one tenants.id at the first
// POST /v1/tenants success: one token yields at most one wizard
// row. Re-binding the SAME tenant is idempotent (safe create
// replay); binding a DIFFERENT tenant returns
// ErrBootstrapBoundElsewhere. Binding an untracked jti creates
// the record (covers sessions minted before a registry restart);
// its expiry is now+the session TTL horizon (recorded on the row
// for observability; founder resolution ignores it — expiry never
// revokes foundership — and memory purge exempts bound records).
// The durable write is authoritative: a failed persist returns
// ErrBootstrapBindUnavailable and leaves no in-memory binding.
func (r *BootstrapRegistry) BindTenant(jti, sub, tenantID string) error {
	if r == nil {
		return nil
	}
	if jti == "" || sub == "" || tenantID == "" {
		return fmt.Errorf("%w: missing binding fields", ErrInvalidBootstrap)
	}
	now := r.clock()
	cur := now().Unix()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeLocked(cur)
	rec, ok := r.sessions[jti]
	if !ok {
		rec = bootstrapRecord{
			sub:         sub,
			boundTenant: tenantID,
			expiry:      now().Add(r.sessionTTL()).Unix(),
		}
	} else {
		if rec.revoked {
			return ErrBootstrapRevoked
		}
		if rec.sub != "" && rec.sub != sub {
			return fmt.Errorf("%w: subject mismatch", ErrInvalidBootstrap)
		}
		if rec.sub == "" {
			rec.sub = sub
		}
		if rec.boundTenant != "" && rec.boundTenant != tenantID {
			return ErrBootstrapBoundElsewhere
		}
		rec.boundTenant = tenantID
		if rec.expiry < now().Add(r.sessionTTL()).Unix() {
			rec.expiry = now().Add(r.sessionTTL()).Unix()
		}
	}
	// Persist FIRST, commit to memory ONLY after the durable write
	// succeeds. A failed write must leave no in-memory binding:
	// otherwise lookup (DB-first, memory-fallback) could report a
	// bound founder that the DB never recorded — split-brain. The
	// create caller fails closed on this error instead of returning
	// a 201 whose founder later gets a PATCH 404.
	if r.db != nil {
		if err := UpsertBootstrapSession(context.Background(),
			func(ctx context.Context, q string, args ...any) (any, error) {
				return r.db.DB.ExecContext(ctx, q, args...)
			},
			jti, sub, tenantID, rec.expiry); err != nil {
			return fmt.Errorf("%w: %w", ErrBootstrapBindUnavailable, err)
		}
	}
	r.sessions[jti] = rec
	return nil
}

// Revoke marks one jti revoked (e.g. operator action). Unknown
// jtis leave a TTL-bound tombstone so a concurrently-presented
// session denies for the window.
func (r *BootstrapRegistry) Revoke(jti string) {
	if r == nil || jti == "" {
		return
	}
	now := r.clock()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeLocked(now().Unix())
	rec, ok := r.sessions[jti]
	if !ok {
		rec = bootstrapRecord{expiry: now().Add(r.sessionTTL()).Unix()}
	}
	rec.revoked = true
	r.sessions[jti] = rec
	if r.db != nil {
		_, _ = r.db.NewUpdate().Model((*models.BootstrapRecordBun)(nil)).Set("revoked = ?", true).Where("jti = ?", jti).Exec(context.Background())
	}
}

// RevokeSubject revokes every tracked session for sub AND records
// the subject revocation so untracked sessions (minted before a
// restart) deny too. This is the SeedOrgAdmin-seed hook: the
// provision.SeedRequest path calls it (via
// provision.NotifyOrgAdminSeeded) when the Org-Admin membership
// lands, ending the bootstrap window.
func (r *BootstrapRegistry) RevokeSubject(sub string) {
	if r == nil || sub == "" {
		return
	}
	now := r.clock()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeLocked(now().Unix())
	for jti, rec := range r.sessions {
		if rec.sub == sub {
			rec.revoked = true
			r.sessions[jti] = rec
			if r.db != nil {
				_, _ = r.db.NewUpdate().Model((*models.BootstrapRecordBun)(nil)).Set("revoked = ?", true).Where("jti = ?", jti).Exec(context.Background())
			}
		}
	}
	r.revokedSubjects[sub] = now().Unix()
}

// lookup enforces revocation for a validated session and returns
// its bound tenant ("" when unbound). Unknown jtis pass — the
// signature is the mint authority; only tracked state can deny.
func (r *BootstrapRegistry) lookup(jti, sub string, issuedAt int64) (string, error) {
	if r == nil {
		return "", nil
	}
	now := r.clock()
	cur := now().Unix()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeLocked(cur)
	if r.db != nil {
		var dbRec models.BootstrapRecordBun
		if err := r.db.NewSelect().Model(&dbRec).Where("jti = ?", jti).Scan(context.Background()); err == nil {
			if dbRec.Revoked {
				return "", ErrBootstrapRevoked
			}
			if dbRec.Sub != "" && dbRec.Sub != sub {
				return "", fmt.Errorf("%w: subject mismatch", ErrInvalidBootstrap)
			}
			return dbRec.BoundTenant, nil
		}
	}
	if rec, ok := r.sessions[jti]; ok {
		if rec.revoked {
			return "", ErrBootstrapRevoked
		}
		if rec.sub != "" && rec.sub != sub {
			return "", fmt.Errorf("%w: subject mismatch", ErrInvalidBootstrap)
		}
		return rec.boundTenant, nil
	}
	if revokedAt, ok := r.revokedSubjects[sub]; ok && issuedAt <= revokedAt {
		return "", ErrBootstrapRevoked
	}
	return "", nil
}

// SubjectForTenant resolves the founder subject recorded for a
// tenant: the `sub` of the binding record whose bound tenant is
// tenantID (TKT-088 subject-continuation). It reports false when
// no single founder exists — unknown tenant, revoked binding,
// purged-and-DB-absent record, or ambiguous bindings — so the
// caller falls back to the current deny. Nil-registry and empty-
// tenant safe (both report false, never panic).
//
// The binding record is durable proof of the founder FACT:
// founder identity does not expire, so expiry is deliberately NOT
// a filter here (TKT-088 lifetime incident: expiry-filtering
// bricked every row older than the binding TTL, which the 1y knob
// cannot fix for old rows). Liveness is enforced where it
// belongs: the presenting credential's own JWT `exp` (validated
// before authorizeRow ever runs), revocation (revoked bindings
// are skipped unconditionally — revocation outlives expiry),
// and subject equality at the call site. An attacker needs a LIVE
// victim credential either way, so the expiry filter stopped no
// attacker while denying legitimate continuations.
//
// Precedence mirrors lookup: when a DB is attached and the query
// succeeds, only DB rows decide (the in-memory map is a fallback /
// cache, not a second authority). Memory purge exempts bound
// records (see purgeLocked), so in-memory founder facts survive
// their nominal expiry exactly like DB rows do.
func (r *BootstrapRegistry) SubjectForTenant(tenantID string) (string, bool) {
	if r == nil || tenantID == "" {
		return "", false
	}
	now := r.clock()
	cur := now().Unix()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeLocked(cur)
	if r.db != nil {
		var dbRows []models.BootstrapRecordBun
		if err := r.db.NewSelect().Model(&dbRows).Where("bound_tenant = ?", tenantID).Scan(context.Background()); err == nil {
			subs := make(map[string]struct{})
			for _, rec := range dbRows {
				if rec.Revoked || rec.Sub == "" {
					continue
				}
				subs[rec.Sub] = struct{}{}
			}
			if len(subs) == 1 {
				for sub := range subs {
					return sub, true
				}
			}
			return "", false
		}
	}
	founder := ""
	found := false
	ambiguous := false
	for _, rec := range r.sessions {
		if rec.boundTenant != tenantID || rec.revoked || rec.sub == "" {
			continue
		}
		if !found {
			founder, found = rec.sub, true
			continue
		}
		if rec.sub != founder {
			ambiguous = true
			break
		}
	}
	if !found || ambiguous {
		return "", false
	}
	return founder, true
}

// purgeLocked drops expired unbound session records, spent
// unknown-JTI tombstones, and spent subject revocations (a subject
// entry lives one session TTL horizon past the revocation — after
// that every session it could cancel has expired on its own, and
// the JWT parser remains the expiry authority for presentation).
//
// Records bound to a tenant are EXEMPT: a binding is the durable
// founder FACT, not session liveness, so it persists for process
// lifetime and resolves old rows exactly like its DB counterpart
// (TKT-088 lifetime incident). Revoked bound records persist too
// — the resolver skips them unconditionally, so revocation
// outlives expiry by construction. Memory cost is one small
// record per created row on a restart-volatile map.
func (r *BootstrapRegistry) purgeLocked(cur int64) {
	for jti, rec := range r.sessions {
		if rec.boundTenant != "" {
			continue
		}
		if cur >= rec.expiry {
			delete(r.sessions, jti)
		}
	}
	for sub, revokedAt := range r.revokedSubjects {
		if cur >= revokedAt+int64(r.sessionTTL().Seconds()) {
			delete(r.revokedSubjects, sub)
		}
	}
}
