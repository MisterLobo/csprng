package authz

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/csprng/core/internal/models"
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
// claim profile (sub + purpose + aud + exp + iat + jti; NO roles,
// NO tenant_id), so the two credentials are never confusable.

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
type BootstrapConfig struct {
	Issuer   string
	Audience string
	Kid      string
	Secret   []byte
	Keys     map[string][]byte
	TTL      time.Duration
	Now      func() time.Time
	Leeway   time.Duration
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
// credential profile: sub + purpose + aud + iss + exp + iat + jti.
// Deliberately NO roles and NO tenant_id — there is nothing for a
// validator to mistake for a grant.
type bootstrapJWTClaims struct {
	Subject  string           `json:"sub"`
	Purpose  string           `json:"purpose"`
	Audience jwt.ClaimStrings `json:"aud,omitempty"`
	Issuer   string           `json:"iss"`
	Expiry   int64            `json:"exp,omitempty"`
	IssuedAt int64            `json:"iat,omitempty"`
	JTI      string           `json:"jti,omitempty"`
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
	secret, err := cfg.bootstrapSigningKey(kid)
	if err != nil {
		return "", "", err
	}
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
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, bc)
	tok.Header["kid"] = kid
	raw, err := tok.SignedString(secret)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrBootstrapUnavailable, err)
	}
	return raw, bc.JTI, nil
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

	sess := &BootstrapSession{
		Subject:  parsed.Subject,
		JTI:      parsed.JTI,
		Expiry:   parsed.Expiry,
		IssuedAt: parsed.IssuedAt,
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
	Now             func() time.Time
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
		_, _ = r.db.NewInsert().Model(&models.BootstrapRecordBun{
			JTI: jti, Sub: sub, BoundTenant: "", Revoked: false, Expiry: expiryUnix,
		}).On("CONFLICT (jti) DO UPDATE SET sub = EXCLUDED.sub, expiry = EXCLUDED.expiry, revoked = EXCLUDED.revoked").Exec(context.Background())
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
	r.sessions[jti] = rec
	if r.db != nil {
		_, _ = r.db.NewInsert().Model(&models.BootstrapRecordBun{
			JTI: jti, Sub: sub, BoundTenant: tenantID, Revoked: false, Expiry: rec.expiry,
		}).On("CONFLICT (jti) DO UPDATE SET sub = EXCLUDED.sub, bound_tenant = EXCLUDED.bound_tenant, revoked = EXCLUDED.revoked, expiry = EXCLUDED.expiry").Exec(context.Background())
	}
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
