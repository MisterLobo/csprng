// Signed, single-use enrollment capability tokens (TKT-396, 2026-11-24
// signed-capability redesign; format changed from plain HMAC to JWT by
// user ruling 2026-11-24).
//
// Auto-release mints a short-lived JWT capability carrying the
// tenant-local user id it just created in `sub`, the closed capability
// label in `role`, the flow in `purpose`, the tenant id in `tenant_id`,
// a nonce in `jti`, and a dedicated audience/issuer/kid namespace. The
// client echoes the token
// through the existing `invite_token` carrier; Enroll verifies the JWT
// signature and audience BEFORE trusting any claim and, on a valid
// provider capability, uses the `sub` as the ceremony tenant id so the
// ceremony writes onto the SAME tenant user row auto-release created.
//
// Security properties, in order of authority:
//  1. the JWT signature + dedicated audience/key (tamper-proof; a
//     capability can never be accepted as a session token and back);
//  2. single-use consumption (a replay is refused after first use);
//  3. a short exp (the token is ephemeral, never persisted as a row).
//
// The `role` claim is a LABEL, not an authz role. It is a closed string
// discriminator ("provider") whose only job is to answer "is this a
// provider-enrollment capability?"; `purpose` ("onboarding") scopes it
// to this flow. Authority is the signature + single-use + short TTL, not
// either label value. No key, token, nonce or payload is logged here.
package authz

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var (
	// ErrCapabilityInvalid is the generic verification failure. One
	// shape for every bad-token class (malformed, bad signature, wrong
	// audience/issuer/kid, expired, wrong label/tenant/user, replay) so
	// no caller can distinguish them and no new denial class exists.
	ErrCapabilityInvalid = errors.New("authz: invalid enrollment capability")
)

const (
	// ProviderEnrollmentPurpose is the pinned purpose of this
	// capability, mirroring the purpose-bound JWT convention
	// (bootstrap.go: BootstrapPurposeTenantBootstrap = "tenant-bootstrap",
	// tenant_session.go, sudo.go). The value names the ONBOARDING FLOW
	// it serves, not a generic "capability" label. It scopes the token
	// to this one flow: a token minted for any other purpose is refused
	// even if its signature is valid.
	ProviderEnrollmentPurpose = "onboarding"

	// CapabilityAudience is the pinned capability-only audience. It is
	// passed to the JWT parser as WithAudience so an absent or wrong
	// audience is refused at the signature-validation boundary — a
	// session JWT can never satisfy it, and vice versa.
	CapabilityAudience = "csprng-enrollment-capability-v1"
	// CapabilityIssuer is the pinned capability-only issuer.
	CapabilityIssuer = "csprng-enrollment-capability-v1"
	// CapabilityKid is the dedicated key id. The key func refuses any
	// other kid, so a capability key cannot verify a session token and
	// a session key cannot verify a capability.
	CapabilityKid = "enrollment-capability-v1"

	// CapabilityKeyDomain domain-separates the derived capability key
	// from the session HS256 key when both come from the same configured
	// secret: the actual HMAC bytes differ, giving a dedicated key
	// namespace with no new required environment variable.
	CapabilityKeyDomain = "csprng-enrollment-capability-v1-key\x00"

	// EnrollmentCapabilityTTL is the short, ephemeral lifetime of a
	// minted capability. It bounds both the signed exp and (transitively)
	// the single-use marker window.
	EnrollmentCapabilityTTL = 15 * time.Minute
)

// CapabilityKind is the capability's closed label type. It is a plain
// string label, NOT an authz Role — a generic "provider" marker
// discriminates the provider-enrollment capability and nothing more.
type CapabilityKind string

const (
	// CapabilityKindProvider is the only label Enroll accepts. Kept as
	// a closed constant rather than a free-form value so an unknown or
	// empty label fails closed.
	CapabilityKindProvider CapabilityKind = "provider"
)

// EnrollmentCapability is the decoded capability shape consumed by the
// ceremony. Field names are internal; the wire shape is capabilityClaims.
type EnrollmentCapability struct {
	// UserID is the tenant-local user id auto-release created (JWT sub
	// and the explicit `user_id` claim). Enroll compares this claim —
	// never a re-derivation — against the stored row before writing.
	UserID uuid.UUID
	// ProviderID is the providers row id auto-release minted in Go
	// (JWT `provider_id`). Not derivable; carried so Enroll can verify
	// the provider row still links to this user before writing ident.
	ProviderID uuid.UUID
	// MembershipRole is the role half of the membership composite PK
	// (user_id, role) — JWT `membership_role` (e.g. "c.independent").
	// There is NO standalone membership id column: the tuple is
	// (user_id, membership_role).
	MembershipRole string
	// Kind is the closed capability label (JWT `role`); a LABEL, not a
	// real authz role.
	Kind CapabilityKind
	// TenantID is the tenant the capability is bound to (JWT tenant_id).
	TenantID string
	// ExpiresAt is the JWT exp (Unix seconds), short-lived.
	ExpiresAt int64
	// Nonce is the single-use key (JWT jti).
	Nonce string
}

// capabilityClaims is a DEDICATED jwt/v5 claim envelope (option (b) of
// the design): it mirrors the standard fields plus `kind` and `jti`
// without adding those fields to the widely-used authz.Claims, so that
// struct cannot drift and no real role is smuggled into a capability.
// It implements jwt.Claims exactly like claims.go's jwtClaims.
type capabilityClaims struct {
	Subject        string `json:"sub"`
	UserID         string `json:"user_id"`
	ProviderID     string `json:"provider_id"`
	MembershipRole string `json:"membership_role"`
	TenantID       string `json:"tenant_id"`
	// Role is the capability-kind LABEL ("provider"), a closed value —
	// not an actual authz role. It is named `role` per the standard JWT
	// claim and the codebase's purpose-bound JWT convention.
	Role     string   `json:"role"`
	Purpose  string   `json:"purpose"`
	Nonce    string   `json:"jti"`
	Audience []string `json:"aud"`
	Issuer   string   `json:"iss"`
	Expiry   int64    `json:"exp"`
	IssuedAt int64    `json:"iat,omitempty"`
}

func (c capabilityClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	if c.Expiry == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(c.Expiry, 0)), nil
}
func (c capabilityClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	if c.IssuedAt == 0 {
		return nil, nil
	}
	return jwt.NewNumericDate(time.Unix(c.IssuedAt, 0)), nil
}
func (c capabilityClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }
func (c capabilityClaims) GetIssuer() (string, error)              { return c.Issuer, nil }
func (c capabilityClaims) GetSubject() (string, error)             { return c.Subject, nil }
func (c capabilityClaims) GetAudience() (jwt.ClaimStrings, error) {
	return jwt.ClaimStrings(c.Audience), nil
}

// CapabilityCodec mints and verifies signed enrollment capabilities.
// Both halves are one interface so a single injected instance shares the
// derived key between auto-release (mint) and Enroll (verify); tests
// inject the same instance on both sides with no global state.
type CapabilityCodec interface {
	MintCapability(ctx context.Context, cap EnrollmentCapability) (string, error)
	VerifyCapability(ctx context.Context, token string) (EnrollmentCapability, error)
}

// JWTCapabilityCodec is the production codec. It reuses jwt/v5 (the
// same wire format as authz.MintClaims) with a dedicated claims struct,
// audience, issuer and kid, and a key domain-separated from the session
// HS256 secret. An empty source secret fails closed on both halves.
type JWTCapabilityCodec struct {
	key []byte
	now func() time.Time
}

var _ CapabilityCodec = (*JWTCapabilityCodec)(nil)

// NewJWTCapabilityCodec derives a capability-specific HMAC key from
// secret via SHA-256(domain || secret), so the key bytes are distinct
// from the session signing key even when sourced from the same env var.
// A nil clock selects time.Now. An empty secret fails closed.
func NewJWTCapabilityCodec(secret []byte, now func() time.Time) *JWTCapabilityCodec {
	if now == nil {
		now = time.Now
	}
	c := &JWTCapabilityCodec{now: now}
	if len(secret) > 0 {
		h := sha256.New()
		_, _ = h.Write([]byte(CapabilityKeyDomain))
		_, _ = h.Write(secret)
		c.key = h.Sum(nil)
	}
	return c
}

// MintCapability signs cap as a compact JWS (HS256) with the dedicated
// audience/issuer/kid. No token, payload or key is logged.
func (c *JWTCapabilityCodec) MintCapability(_ context.Context, cap EnrollmentCapability) (string, error) {
	if len(c.key) == 0 {
		return "", ErrCapabilityInvalid
	}
	if err := validateCapabilityShape(cap); err != nil {
		return "", err
	}
	nowUnix := c.now().Unix()
	if cap.ExpiresAt <= nowUnix {
		return "", ErrCapabilityInvalid
	}
	claims := capabilityClaims{
		Subject:        cap.UserID.String(),
		UserID:         cap.UserID.String(),
		ProviderID:     cap.ProviderID.String(),
		MembershipRole: cap.MembershipRole,
		TenantID:       cap.TenantID,
		Role:           string(cap.Kind),
		Purpose:        ProviderEnrollmentPurpose,
		Nonce:          cap.Nonce,
		Audience:       []string{CapabilityAudience},
		Issuer:         CapabilityIssuer,
		Expiry:         cap.ExpiresAt,
		IssuedAt:       nowUnix,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = CapabilityKid
	token, err := tok.SignedString(c.key)
	if err != nil {
		return "", fmt.Errorf("%w: sign: %v", ErrCapabilityInvalid, err)
	}
	return token, nil
}

// VerifyCapability parses and verifies the JWT: signature first (the
// jwt/v5 parser checks it before claims), then the pinned audience,
// issuer, kid and exp. Only after the signature verifies is any claim
// trusted. Every failure returns the one generic ErrCapabilityInvalid
// shape. The closed provider label is compared constant-time.
func (c *JWTCapabilityCodec) VerifyCapability(_ context.Context, token string) (EnrollmentCapability, error) {
	var zero EnrollmentCapability
	if len(c.key) == 0 {
		return zero, ErrCapabilityInvalid
	}
	keyFunc := func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid != CapabilityKid {
			return nil, ErrCapabilityInvalid
		}
		// Reject any algorithm other than HS256 (alg=none included).
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok || t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, ErrCapabilityInvalid
		}
		return c.key, nil
	}
	parsed := &capabilityClaims{}
	tok, err := jwt.ParseWithClaims(token, parsed, keyFunc,
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(CapabilityAudience),
		jwt.WithIssuer(CapabilityIssuer),
		// The parser's exp check must use the SAME injected clock as
		// the mint/semantic checks, or hermetic fixed-clock tests
		// (2026-09-27) read as expired against the real wall clock.
		jwt.WithTimeFunc(c.now),
	)
	if err != nil || tok == nil || !tok.Valid {
		return zero, ErrCapabilityInvalid
	}
	uid, err := uuid.Parse(parsed.Subject)
	if err != nil {
		return zero, ErrCapabilityInvalid
	}
	// The explicit row-identity claims are authoritative for the
	// existence check: sub and user_id must agree, and provider_id must
	// be a real UUID. No re-derivation is trusted here.
	userClaim, err := uuid.Parse(parsed.UserID)
	if err != nil || userClaim != uid {
		return zero, ErrCapabilityInvalid
	}
	providerID, err := uuid.Parse(parsed.ProviderID)
	if err != nil || providerID == uuid.Nil {
		return zero, ErrCapabilityInvalid
	}
	// The membership is identified by (user_id, membership_role); the
	// role half must be a real provider-side role.
	if !Role(parsed.MembershipRole).IsProviderSide() {
		return zero, ErrCapabilityInvalid
	}
	if _, err := uuid.Parse(parsed.TenantID); err != nil {
		return zero, ErrCapabilityInvalid
	}
	if parsed.Nonce == "" || parsed.Expiry <= c.now().Unix() {
		return zero, ErrCapabilityInvalid
	}
	// Purpose scopes the token to the onboarding flow (constant-time).
	// A token signed for any other purpose is refused even with a valid
	// signature.
	if !hmac.Equal([]byte(parsed.Purpose), []byte(ProviderEnrollmentPurpose)) {
		return zero, ErrCapabilityInvalid
	}
	// The `role` claim is a closed capability-kind LABEL, compared
	// constant-time. A wrong, unknown or empty label is fail-closed.
	if !hmac.Equal([]byte(parsed.Role), []byte(CapabilityKindProvider)) {
		return zero, ErrCapabilityInvalid
	}
	return EnrollmentCapability{
		UserID:         uid,
		ProviderID:     providerID,
		MembershipRole: parsed.MembershipRole,
		Kind:           CapabilityKind(parsed.Role),
		TenantID:       parsed.TenantID,
		ExpiresAt:      parsed.Expiry,
		Nonce:          parsed.Nonce,
	}, nil
}

// validateCapabilityShape rejects structurally invalid payloads before
// signing (no plaintext email or tag is ever a field — only the derived
// user id, tenant id, label, expiry and nonce).
func validateCapabilityShape(cap EnrollmentCapability) error {
	if cap.UserID == uuid.Nil || cap.ProviderID == uuid.Nil {
		return ErrCapabilityInvalid
	}
	// The membership identity is the composite (user_id, role): no
	// standalone membership id exists, so the role half is carried and
	// must be a real provider-side authz role.
	if !Role(cap.MembershipRole).IsProviderSide() {
		return ErrCapabilityInvalid
	}
	if _, err := uuid.Parse(cap.TenantID); err != nil {
		return ErrCapabilityInvalid
	}
	if cap.Nonce == "" || cap.Kind == "" {
		return ErrCapabilityInvalid
	}
	return nil
}

// CapabilityConsumer is the single-use seam injected through
// EnrollmentDeps. Consume atomically records the use of tokenHash.
//   - (true, nil)  — this call consumed the capability (first use);
//   - (false, nil) — already consumed (replay) — refused;
//   - (false, err) — store failure — the caller fails closed.
//
// The seam keeps hermetic tests off any real datastore: they inject a
// test-local in-memory consumer. No global client is ever consulted by
// the ceremony.
type CapabilityConsumer interface {
	Consume(ctx context.Context, tokenHash string) (bool, error)
}

// capabilityConsumeSchemaKey carries the tenant schema into the single-use
// consume. The CapabilityConsumer interface deliberately takes only
// (ctx, tokenHash), so the schema Enroll resolved from its server-side
// TenantChannel rides on ctx — never a client hint, never a package global.
// No schema means the production store adapter fails closed.
type capabilityConsumeSchemaKey struct{}

// WithCapabilityConsumeSchema returns ctx carrying the tenant schema for
// this capability's single-use consume. Empty schemas are a no-op so the
// store adapter still fails closed instead of defaulting to a schema.
func WithCapabilityConsumeSchema(ctx context.Context, schema string) context.Context {
	if schema == "" {
		return ctx
	}
	return context.WithValue(ctx, capabilityConsumeSchemaKey{}, schema)
}

// CapabilityConsumeSchemaFrom returns the tenant schema set by
// WithCapabilityConsumeSchema, or "" when absent. It is exported so the
// production redemption-store adapter (which lives in providerjourney,
// below authz in the dependency order) can open the tenant handle.
func CapabilityConsumeSchemaFrom(ctx context.Context) string {
	schema, _ := ctx.Value(capabilityConsumeSchemaKey{}).(string)
	return schema
}

// RedemptionCapabilityConsumer is the production single-use adapter.
// It reuses the existing provider_redemption_tokens.consumed_at marker
// (TKT-331e) keyed by the capability jti (the SHA-256 hex of the
// auto-release redemption token): no new persisted token row and no
// migration. Store nil selects the package redemption-store seam.
type RedemptionCapabilityConsumer struct {
	Store RedemptionTokenStore
}

var _ CapabilityConsumer = RedemptionCapabilityConsumer{}

// Consume marks tokenHash used once. An unknown, consumed or expired
// redemption row is a replay/refusal (false, nil); a store failure is
// (false, err) so the ceremony fails closed to the anchor derivation.
func (c RedemptionCapabilityConsumer) Consume(ctx context.Context, tokenHash string) (bool, error) {
	store := c.Store
	if store == nil {
		store = ProviderRedemptionStore
	}
	if store == nil || tokenHash == "" {
		return false, fmt.Errorf("authz: capability consumer unavailable")
	}
	rec, err := store.FindTokenByHash(ctx, tokenHash)
	if err != nil {
		return false, err
	}
	if rec == nil || rec.ConsumedAt != nil || !rec.ExpiresAt.After(redemptionNow()) {
		return false, nil
	}
	if err := store.ConsumeToken(ctx, tokenHash, redemptionNow()); err != nil {
		return false, err
	}
	return true, nil
}

// RedemptionNonce derives the capability jti from a bare auto-release
// redemption token: SHA-256 hex, the same value the redemption store
// keys on. This binds single-use to the existing consumed_at marker with
// no new row and no plaintext token in the capability payload.
func RedemptionNonce(redemptionToken string) string {
	sum := sha256.Sum256([]byte(redemptionToken))
	return hex.EncodeToString(sum[:])
}

// TenantIdentOnlyWriter is the narrow ceremony seam for the verified
// capability path: it writes ONLY the ident row
// (sub=loginID, user_id=req.UserID, record) and never a users,
// memberships or party row — auto-release already wrote those. It is an
// OPTIONAL capability on TenantIdentityStore (like
// TenantRolesByUserIDStore): a store without it declines token
// authority (fail closed), and the no-token consumer path is untouched.
type TenantIdentOnlyWriter interface {
	EnsureIdentOnly(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error)
}

// AutoReleaseRowVerifier is the OPTIONAL capability on TenantIdentityStore
// that confirms the auto-release rows a capability claims still exist,
// before the ident row is written:
//   - the tenant users row with id == userID exists;
//   - the providers row with id == providerID AND user_id == userID exists;
//   - an ACTIVE c.independent membership for userID exists.
//
// Any miss, mismatch or store error is fail-closed (return false): the
// ceremony keeps the no-token behavior and writes NO ident, so no orphan
// ident can point at a removed or changed auto-release row.
type AutoReleaseRowVerifier interface {
	VerifyAutoReleaseRows(ctx context.Context, ch TenantChannel, userID, providerID uuid.UUID, membershipRole string) (bool, error)
}
