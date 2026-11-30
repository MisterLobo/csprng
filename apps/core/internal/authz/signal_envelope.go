package authz

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Signal HMAC-bytes assertion envelope (TKT-070 reconciliation).
//
// CANONICAL form going forward: the `src/token.rs` HMAC-bytes
// envelope — `u32 BE payload length || JSON payload || 32-byte
// HMAC-SHA256 tag` over the payload. Rationale (TKT-070 Decision
// log, "HMAC-bytes is canonical"): Signal never mints JWTs (ticket
// scope: "HMAC-bytes via src/token.rs, NOT a JWT claim envelope");
// the ADR-017 bytes-envelope direction and the auth.proto
// bytes-native framing both point at opaque bytes, not JWT text;
// and the interim HS256-JWT form exists only because Phase 1
// needed a signature-checked exchange input hermetically. The
// interim JWT form (MintAssertion / ValidateAssertion) is
// INTERIM-DEPRECATED — kept for interop/tests until ADR-017 §3
// ratifies the final envelope, then removed (follow-up).
//
// Key distribution: Core verifies with the configured shared
// secret (ExchangeConfig.SignalHMACKey, env
// CSPRNG_SIGNAL_HMAC_SECRET falling back to CSPRNG_SIGNAL_SECRET).
// Signal's spike `AssertionIssuer::generate()` uses a per-boot
// ephemeral key its own `verify` closes over — Core can never
// verify those bytes. Production Signal issuance MUST HMAC with
// the shared secret for Core-bound assertions; that Signal-side
// change is an explicit follow-up (out of scope here — this slice
// lands the Core verify path + test/interop minter). Until it
// lands, the interop seam is exercised with Core-minted envelopes
// (MintSignalEnvelope) keyed by the test secret.
//
// Unified validation: both forms validate to the same *Assertion
// (identity only — no tenancy, per R3), feed the same
// DeriveTenancy → MintCoreJWT tail (MintForAssertion), share one
// jti single-use tracker (SeenJTIs.CheckAndTrack — HMAC jtis key
// on the hex of the 16-byte id), and deny with the same generic
// body. A probe cannot tell which form it presented.

// SignalHMACEnvelopeVersion is the envelope version byte the
// payload's `v` must carry (mirrors token.rs ENVELOPE_VERSION).
const SignalHMACEnvelopeVersion = 1

// SignalHMACMarkerKid is the Assertion.Kid carried for HMAC-form
// assertions. The envelope has no `kid` header (the key is the
// single configured shared secret, not a dispatched set); the
// marker keeps the form visible in logs/audit without implying a
// dispatch that does not exist.
const SignalHMACMarkerKid = "signal-hmac-v1"

// signalEnvelopeBody is the byte-compatible mirror of token.rs
// AssertionBody: field order (v, sub, iss, aud, iat, exp, jti) and
// the 16-element numeric jti array match the serde_json layout, so
// envelopes minted on either side verify on the other. encoding/json
// unmarshals a 16-number array into [16]byte element-wise (length
// mismatch errors → malformed).
type signalEnvelopeBody struct {
	V   uint8    `json:"v"`
	Sub string   `json:"sub"`
	Iss string   `json:"iss"`
	Aud string   `json:"aud"`
	Iat uint64   `json:"iat"`
	Exp uint64   `json:"exp"`
	Jti [16]byte `json:"jti"`
}

// signalEnvelopeTagLen is the HMAC-SHA256 tag length (mirrors
// token.rs TAG_LEN).
const signalEnvelopeTagLen = 32

// LooksLikeSignalEnvelope reports whether raw has the HMAC
// envelope shape (length-prefix consistent). It authenticates
// nothing — ParseSignalEnvelope does that. A real interim-JWT
// assertion is base64url text and fails this check by
// construction, so form detection never misroutes it.
func LooksLikeSignalEnvelope(raw []byte) bool {
	if len(raw) < 4+1+signalEnvelopeTagLen {
		return false
	}
	n := int(binary.BigEndian.Uint32(raw[:4]))
	if n <= 0 {
		return false
	}
	return len(raw) == 4+n+signalEnvelopeTagLen
}

// ParseSignalEnvelope verifies a canonical HMAC-bytes assertion:
// envelope shape, MAC (constant-time), version, issuer allowlist,
// audience, lifetime, subject presence. Returns the *Assertion on
// success (JTI hex-encoded for the shared single-use tracker).
// Every denial wraps ErrInvalidAssertion — same sentinel as the
// JWT form, so the exchange boundary never leaks which check
// failed or which form was presented.
func ParseSignalEnvelope(raw []byte, cfg ExchangeConfig) (*Assertion, error) {
	if len(cfg.SignalHMACKey) == 0 {
		return nil, fmt.Errorf("%w: no HMAC key configured", errAssertionSig)
	}
	if len(cfg.AllowedIssuers) == 0 {
		return nil, fmt.Errorf("%w: no trusted issuers configured", errAssertionIssuer)
	}
	if len(raw) < 4+1+signalEnvelopeTagLen {
		return nil, errAssertionMalformed
	}
	n := int(binary.BigEndian.Uint32(raw[:4]))
	if n <= 0 || len(raw) != 4+n+signalEnvelopeTagLen {
		return nil, errAssertionMalformed
	}
	payload := raw[4 : 4+n]
	tag := raw[4+n:]

	mac := hmac.New(sha256.New, cfg.SignalHMACKey)
	mac.Write(payload)
	if !hmac.Equal(mac.Sum(nil), tag) {
		return nil, errAssertionSig
	}

	var body signalEnvelopeBody
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return nil, fmt.Errorf("%w: %v", errAssertionMalformed, err)
	}
	if body.V != SignalHMACEnvelopeVersion {
		return nil, errAssertionMalformed
	}
	if body.Sub == "" || len(body.Sub) > MaxSubLen {
		return nil, errAssertionSubject
	}
	if body.Iss == "" || !IssuerAllowed(body.Iss, cfg.AllowedIssuers) {
		return nil, errAssertionIssuer
	}
	if cfg.ExpectedAudience != "" && body.Aud != cfg.ExpectedAudience {
		return nil, errAssertionAudience
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	nowUnix := uint64(now().Unix())
	if body.Iat > nowUnix || nowUnix >= body.Exp {
		return nil, errAssertionExpired
	}
	if body.Exp == 0 {
		return nil, errAssertionExpired
	}
	// Leeway applies to expiry only (mirrors ValidateAssertion):
	// the iat check above stays strict per the token.rs shape.
	if cfg.Leeway != 0 {
		if now().Add(cfg.Leeway).After(time.Unix(int64(body.Exp), 0)) {
			return nil, errAssertionExpired
		}
	}
	return &Assertion{
		Subject:  body.Sub,
		Issuer:   body.Iss,
		Audience: []string{body.Aud},
		Expiry:   int64(body.Exp),
		IssuedAt: int64(body.Iat),
		Kid:      SignalHMACMarkerKid,
		JTI:      hex.EncodeToString(body.Jti[:]),
	}, nil
}

// ValidateAssertionBytes validates a Signal assertion in EITHER
// envelope form and returns the unified *Assertion:
//
//   - HMAC-bytes (canonical): attempted when the bytes carry the
//     envelope shape AND a shared HMAC key is configured. A MAC
//     failure denies outright (no JWT fallback — falling back
//     would let a tampered envelope probe a second parser).
//   - Interim HS256-JWT bytes: everything else, via the existing
//     ValidateAssertion string path (trimmed, as before).
//
// HMAC-shaped bytes with NO key configured fall through to the
// JWT path and deny generically there (fail-closed without
// breaking the interim form when HMAC is undisabled... i.e. when
// the deployment has not configured HMAC yet).
func ValidateAssertionBytes(raw []byte, cfg ExchangeConfig) (*Assertion, error) {
	if len(cfg.SignalHMACKey) > 0 && LooksLikeSignalEnvelope(raw) {
		return ParseSignalEnvelope(raw, cfg)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errAssertionMalformed
	}
	return ValidateAssertion(trimmed, cfg)
}

// SignalEnvelopeParams is the Core-side mint input for canonical
// HMAC envelopes (tests + interop harness). Production Signal code
// owns its own issuer; Core only verifies. Mirrors token.rs issue:
// empty sub / empty issuer / empty key fail closed; a zero Jti
// draws fresh randomness (crypto/rand); Exp defaults to
// Iat+300s when unset (spike-interim window, test vector only —
// final lifetimes OPEN per ADR-017 §3).
type SignalEnvelopeParams struct {
	Sub      string
	Issuer   string
	Audience string
	Key      []byte
	Iat      uint64
	Exp      uint64
	Jti      [16]byte
}

// MintSignalEnvelope mints a canonical HMAC-bytes assertion for
// tests and interop harnesses. The payload layout is
// byte-compatible with token.rs issue so either side's bytes
// verify on the other.
func MintSignalEnvelope(p SignalEnvelopeParams) ([]byte, error) {
	if p.Sub == "" || len(p.Sub) > MaxSubLen {
		return nil, fmt.Errorf("%w: bad sub", ErrInvalidAssertion)
	}
	if p.Issuer == "" {
		return nil, fmt.Errorf("%w: missing iss", ErrInvalidAssertion)
	}
	if len(p.Key) == 0 {
		return nil, fmt.Errorf("%w: empty HMAC key", ErrInvalidAssertion)
	}
	jti := p.Jti
	if jti == ([16]byte{}) {
		if _, err := rand.Read(jti[:]); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidAssertion, err)
		}
	}
	exp := p.Exp
	if exp == 0 {
		exp = p.Iat + 300
	}
	body := signalEnvelopeBody{
		V:   SignalHMACEnvelopeVersion,
		Sub: p.Sub,
		Iss: p.Issuer,
		Aud: p.Audience,
		Iat: p.Iat,
		Exp: exp,
		Jti: jti,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidAssertion, err)
	}
	mac := hmac.New(sha256.New, p.Key)
	mac.Write(payload)
	tag := mac.Sum(nil)
	out := make([]byte, 0, 4+len(payload)+signalEnvelopeTagLen)
	var prefix [4]byte
	binary.BigEndian.PutUint32(prefix[:], uint32(len(payload)))
	out = append(out, prefix[:]...)
	out = append(out, payload...)
	out = append(out, tag...)
	return out, nil
}

// MintForAssertion runs the shared exchange tail for a validated
// assertion of EITHER form: server-side tenancy derivation
// (Repair R3 — the exchange-time enablement half of the auth.md §1
// revocation MUST), Core JWT mint, and mint re-validation before
// return. Both envelope paths converge here so there is one mint
// discipline, not two.
//
// TKT-141 S2 — the subject shape follows the REGIME (see
// DeriveTenancy):
//
//   - Channel present (C-side / B2 tenant channel): the subject is the
//     tenant-local login identifier and resolves INSIDE that tenant;
//     the minted token carries the tenant-local identity id as its
//     `sub` (never the anchor row id, which is shared across the same
//     human's tenancies), the channel's tenant id, and the tenant's
//     roles.
//   - Channel absent (B1/ops + legacy single-scope rows): the TKT-100
//     subject rule applies unchanged — email identities map through the
//     shared users table, UUID subjects pass through — and the minted
//     token carries the resolved platform UUID, so downstream
//     membership lookups and tenant gates see one subject shape.
//
// The two regimes mint DIFFERENT sub values on purpose: reusing the
// anchor/platform id as a C-side session subject is the shared-session
// model ADR-025:104 removes.
func MintForAssertion(ctx context.Context, a *Assertion, mint MintConfig, repo MembershipRepository) (string, *Claims, error) {
	if a == nil {
		return "", nil, ErrInvalidAssertion
	}
	var (
		tenantID string
		roles    []string
		sub      string
	)
	if ch, ok := TenantChannelFrom(ctx); ok {
		// TKT-202: ONE resolution serves both the tenancy and the
		// subject. These were two reads, the second keyed on
		// `a.Subject` — which is an EMAIL for a C-side login, and the
		// tenant store keys on the login identifier, so the second read
		// missed for exactly the population this path exists to serve.
		// TenantIdentityInChannel handles both shapes.
		ident, identErr := TenantIdentityInChannel(ctx, ch, a.Subject, repo)
		if identErr != nil {
			return "", nil, identErr
		}
		return MintForIdentity(ctx, ident, mint)
	} else {
		uid, err := resolveSubjectUID(ctx, a.Subject, repo)
		if err != nil {
			return "", nil, err
		}
		tenantID, roles, err = deriveTenancyForUID(ctx, uid, repo)
		if err != nil {
			return "", nil, err
		}
		sub = uid.String()
	}
	raw, err := MintCoreJWT(sub, tenantID, roles, mint)
	if err != nil {
		return "", nil, err
	}
	vcfg := ValidateConfig{
		ExpectedAudience: mint.Audience,
		ExpectedIssuer:   mint.Issuer,
		Now:              mint.Now,
	}
	if mint.Transit != nil {
		if mint.VerificationKeyFunc != nil {
			vcfg.KeyFunc = mint.VerificationKeyFunc
		} else {
			return "", nil, fmt.Errorf("authz: Transit armed but no VerificationKeyFunc configured")
		}
	} else if len(mint.Keys) > 0 {
		vcfg.KeyFunc = KeyFuncForSecrets(mint.Keys)
	} else {
		vcfg.Secret = mint.Secret
	}
	claims, err := ValidateClaims(raw, vcfg)
	if err != nil {
		return "", nil, fmt.Errorf("authz: minted token failed validation: %w", err)
	}
	return raw, claims, nil
}

// MintForIdentity mints a Core JWT for a PRE-RESOLVED tenant
// identity (same minter discipline as MintForAssertion's tail:
// deriveTenancyFor → MintCoreJWT → ValidateClaims). Its caller
// resolved the identity through a different derivation than the
// assertion-subject path — the live wizard population, whose
// provider grant sits under the (tenant, email_lookup)-derived
// user id in the SAME derived channel (tenant_provider_identity.go).
// The mint remains server-side-only: the identity is derived from
// the authenticated email, never presented.
func MintForIdentity(ctx context.Context, ident TenantIdentity, mint MintConfig) (string, *Claims, error) {
	tenantID, roles, err := deriveTenancyFor(ident)
	if err != nil {
		return "", nil, err
	}
	raw, err := MintCoreJWT(ident.UserID.String(), tenantID, roles, mint)
	if err != nil {
		return "", nil, err
	}
	vcfg := ValidateConfig{
		ExpectedAudience: mint.Audience,
		ExpectedIssuer:   mint.Issuer,
		Now:              mint.Now,
	}
	if mint.Transit != nil {
		if mint.VerificationKeyFunc != nil {
			vcfg.KeyFunc = mint.VerificationKeyFunc
		} else {
			return "", nil, fmt.Errorf("authz: Transit armed but no VerificationKeyFunc configured")
		}
	} else if len(mint.Keys) > 0 {
		vcfg.KeyFunc = KeyFuncForSecrets(mint.Keys)
	} else {
		vcfg.Secret = mint.Secret
	}
	claims, err := ValidateClaims(raw, vcfg)
	if err != nil {
		return "", nil, fmt.Errorf("authz: minted token failed validation: %w", err)
	}
	return raw, claims, nil
}

// ExchangeAssertionBytes runs the full Core exchange for a Signal
// assertion in EITHER envelope form: validate (form-detected) →
// derive tenancy server-side → mint Core JWT profile v1. It is the
// bytes-native entry the gRPC handler serves; the string-form
// ExchangeAssertion below delegates its tail to MintForAssertion
// so both entries share one mint discipline.
func ExchangeAssertionBytes(ctx context.Context, raw []byte, ex ExchangeConfig, mint MintConfig, repo MembershipRepository) (string, *Claims, error) {
	a, err := ValidateAssertionBytes(raw, ex)
	if err != nil {
		return "", nil, err
	}
	return MintForAssertion(ctx, a, mint, repo)
}
