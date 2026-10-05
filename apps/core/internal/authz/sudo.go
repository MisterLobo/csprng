// Sudo-mode step-up enforcement (TKT-227; accepted model ADR-026 sudo
// bullet, ACCEPTED 2026-10-05).
//
// This file owns the server-side sudo bound over the TKT-113 residual:
// a stolen refresh chain alone buys no Tier-2 or Tier-3 access, because
// sensitive re-obtain needs a fresh auth event regardless of
// refresh-chain validity. Rotation mechanics stay with TKT-113 — sudo
// bounds the immortal chain, never fixes it.
//
// # Tiers (decided here, TTL included)
//
//   - Tier-1 view-own: silent. A valid session alone suffices; no step-up
//     record is required in or out of TTL.
//   - Tier-2 unmask-counterparty: step-up on the first operation per
//     window. One grant covers the window; the window never extends.
//   - Tier-3 export/rotate: fresh full step-up EVERY operation, no
//     carryover. A Tier-2 window grant never authorizes Tier-3, and a
//     Tier-3 grant is single-use for exactly one operation id.
//   - Recovery is excluded: it rides its own ceremony (scope F lane).
//
// # TTL: 15 minutes, absolute, never sliding
//
// SudoTTL is 15 minutes pinned against the Phase-1 session lifetime
// (InterimAccessTTL = 1 hour, mint.go:42): the sudo window is strictly
// shorter than the access lifetime it rides on, so a compromised session
// yields at most a 15-minute sensitive window, and expiry of the access
// token always kills sudo with it. Absolute (not sliding): a successful
// Tier-2 authorization MUST NOT extend SudoExpiresAt — otherwise steady
// activity would hold sensitive access open indefinitely, re-creating
// the immortal chain this bound exists to cut. The boundary denies
// closed: now >= SudoExpiresAt denies.
//
// # Ceremony per arm
//
//   - ArmOpaqueReLogin: OPAQUE re-login round trip (server-verified proof).
//   - ArmPasskeyPRF: passkey PRF evaluated locally (one-touch).
//
// Both arms terminate at the same grant shape (the same SudoRecord,
// authorizing the same rootKEK re-obtain downstream) — the arms differ
// in round-trip cost, never in what they unlock. No uniform offline
// promise is made: the OPAQUE arm needs the server round trip.
//
// # Server last-step-up record
//
// The record is bound to the ROTATING session id (Core JWT jti), never
// to a stable user id: refresh-token reuse kills the session, and
// RevokeSession kills its sudo grants alongside it. Shape:
//
//	{session_id, tenant, sub, stepped_up_at, arm, sudo_expires_at, purpose-scope}
//
// Records are HMAC-sealed at rest (server key): Load verifies the tag
// and fails closed on any tamper, so a mutated expiry denies rather
// than extends.
//
// # Denial discipline
//
// One generic error (ErrSudoDenied) covers expired, wrong-credential,
// tampered, missing, and mismatched records alike — callers (and audit
// rows) cannot distinguish them, so no oracle exists. Fail closed on
// every inconclusive shape: nil store, nil record, empty session,
// unknown tier, empty Tier-3 op id, zero key.
//
// Time is an explicit parameter on every time-reading function
// (fakeable clock, deterministic tests).
package authz

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// SudoTTL is the sudo window: 15 minutes, absolute, never sliding.
// Justification (vs session/refresh lifetimes): the Phase-1 Core access
// lifetime is InterimAccessTTL = 1 hour (mint.go:42); SudoTTL is a
// strict fraction of it so sudo always dies no later than the session
// it rides on, and a stolen refresh chain (TKT-113 residual: refresh
// verifies-and-echoes without rotation) yields at most 15 minutes of
// Tier-2 access and zero Tier-3 access (Tier-3 is per-operation fresh
// regardless of TTL). Absolute because sliding would let steady
// activity hold the sensitive window open without a fresh auth event —
// the exact immortal-chain shape this ticket bounds.
const SudoTTL = 15 * time.Minute

// SudoTier is the sensitivity tier of an operation.
type SudoTier int

const (
	// Tier1ViewOwn is silent: a valid session suffices, no step-up.
	Tier1ViewOwn SudoTier = 1
	// Tier2UnmaskCounterparty needs a step-up grant once per window.
	Tier2UnmatchCounterparty SudoTier = 2
	// Tier3ExportRotate needs a fresh full step-up every operation.
	Tier3ExportRotate SudoTier = 3
)

// Tier2UnmaskCounterparty is the canonical name for tier 2 (the const
// above carries a historic spelling alias; both denote the same tier).
// Callers should use Tier2UnmaskCounterparty.
const Tier2UnmaskCounterparty = Tier2UnmatchCounterparty

// String renders the tier for audit metadata (closed vocabulary).
func (t SudoTier) String() string {
	switch t {
	case Tier1ViewOwn:
		return "tier-1"
	case Tier2UnmatchCounterparty:
		return "tier-2"
	case Tier3ExportRotate:
		return "tier-3"
	default:
		return "tier-unknown"
	}
}

// SudoArm is the step-up ceremony arm that produced a grant.
type SudoArm string

const (
	// ArmOpaqueReLogin is the OPAQUE re-login round-trip arm.
	ArmOpaqueReLogin SudoArm = "opaque-relogin"
	// ArmPasskeyPRF is the passkey-PRF local-evaluation arm.
	ArmPasskeyPRF SudoArm = "passkey-prf"
)

// validArm reports whether arm is a decided ceremony arm.
func validArm(arm SudoArm) bool {
	return arm == ArmOpaqueReLogin || arm == ArmPasskeyPRF
}

// Purpose scopes carried on the record.
const (
	// PurposeTier2Window covers Tier-2 operations for one TTL window.
	PurposeTier2Window = "tier2-window"
	// PurposeTier3Prefix prefixes single-operation Tier-3 scopes
	// ("tier3:<opID>"): one grant, one operation, no carryover.
	PurposeTier3Prefix = "tier3:"
)

// Tier3Purpose returns the single-use purpose scope for opID.
func Tier3Purpose(opID string) string {
	return PurposeTier3Prefix + opID
}

// SudoRecord is the server last-step-up record. It is bound to the
// rotating session id (Core JWT jti): never to a stable user id.
type SudoRecord struct {
	SessionID     string    `json:"session_id"`
	Tenant        string    `json:"tenant"`
	Sub           string    `json:"sub"`
	SteppedUpAt   time.Time `json:"stepped_up_at"`
	Arm           SudoArm   `json:"arm"`
	SudoExpiresAt time.Time `json:"sudo_expires_at"`
	PurposeScope  string    `json:"purpose_scope"`
}

// ErrSudoDenied is the SINGLE generic denial for every sudo failure:
// expired, wrong credential, tampered record, missing record, session
// mismatch, consumed Tier-3 grant. One error, no cause — expired vs
// wrong-credential are indistinguishable by construction (no oracle).
var ErrSudoDenied = errors.New("sudo: step-up required")

// StepUpOpaque performs the OPAQUE re-login arm: proofOK is the
// server-side verdict on the OPAQUE round trip (false = wrong
// credential). A valid proof mints a Tier-2 window grant terminating
// at the same rootKEK re-obtain as the passkey arm.
func StepUpOpaque(sessionID, tenant, sub string, proofOK bool, now time.Time) (*SudoRecord, error) {
	return stepUp(ArmOpaqueReLogin, sessionID, tenant, sub, proofOK, PurposeTier2Window, now)
}

// StepUpPasskey performs the passkey-PRF arm: prfOK is the local PRF
// verification verdict (false = wrong credential). A valid evaluation
// mints a Tier-2 window grant terminating at the same rootKEK re-obtain
// as the OPAQUE arm.
func StepUpPasskey(sessionID, tenant, sub string, prfOK bool, now time.Time) (*SudoRecord, error) {
	return stepUp(ArmPasskeyPRF, sessionID, tenant, sub, prfOK, PurposeTier2Window, now)
}

// StepUpTier3 mints the fresh full step-up for ONE Tier-3 operation via
// either arm (ceremonyOK = arm verification verdict). The grant's
// purpose scope names exactly opID: it authorizes that operation once
// and nothing else — no carryover into any later operation, even
// inside the TTL.
func StepUpTier3(arm SudoArm, sessionID, tenant, sub, opID string, ceremonyOK bool, now time.Time) (*SudoRecord, error) {
	if !validArm(arm) {
		return nil, ErrSudoDenied
	}
	if strings.TrimSpace(opID) == "" {
		return nil, ErrSudoDenied
	}
	return stepUp(arm, sessionID, tenant, sub, ceremonyOK, Tier3Purpose(opID), now)
}

// stepUp is the shared grant mint: both arms terminate here, so both
// produce the identical record shape (same rootKEK re-obtain
// downstream). TTL is absolute: SudoExpiresAt = now + SudoTTL, never
// derived from any prior grant.
func stepUp(arm SudoArm, sessionID, tenant, sub string, ceremonyOK bool, purpose string, now time.Time) (*SudoRecord, error) {
	if !validArm(arm) {
		return nil, ErrSudoDenied
	}
	if !ceremonyOK {
		// Wrong credential denies with the SAME generic error as
		// expiry — no oracle.
		return nil, ErrSudoDenied
	}
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(tenant) == "" || strings.TrimSpace(sub) == "" {
		return nil, ErrSudoDenied
	}
	if strings.TrimSpace(purpose) == "" {
		return nil, ErrSudoDenied
	}
	if now.IsZero() {
		return nil, ErrSudoDenied
	}
	return &SudoRecord{
		SessionID:     sessionID,
		Tenant:        tenant,
		Sub:           sub,
		SteppedUpAt:   now.UTC(),
		Arm:           arm,
		SudoExpiresAt: now.UTC().Add(SudoTTL),
		PurposeScope:  purpose,
	}, nil
}

// Authorize enforces step-up for one operation. sessionValid is the
// session check (valid Core JWT, unrevoked); rec is the loaded server
// record (nil when none). sessionID/tenant/sub are the presenting
// session's server-derived binding — the record must match all three.
//
//   - Tier-1: allowed with a valid session; the record is irrelevant
//     (silent in and out of TTL).
//   - Tier-2: requires a live Tier-2 window grant for this session.
//   - Tier-3: requires a live single-use grant naming exactly opID.
//
// Authorization NEVER mutates the record (no sliding): expiry is read,
// never extended. Every inconclusive shape denies.
func Authorize(tier SudoTier, sessionID, tenant, sub, opID string, rec *SudoRecord, sessionValid bool, now time.Time) error {
	if !sessionValid {
		return ErrSudoDenied
	}
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(tenant) == "" || strings.TrimSpace(sub) == "" {
		return ErrSudoDenied
	}
	if now.IsZero() {
		return ErrSudoDenied
	}
	switch tier {
	case Tier1ViewOwn:
		// Silent: a valid session suffices, in or out of TTL.
		return nil
	case Tier2UnmatchCounterparty:
		if rec == nil {
			return ErrSudoDenied
		}
		if !recordBindingOK(rec, sessionID, tenant, sub) {
			return ErrSudoDenied
		}
		if !liveAt(rec, now) {
			return ErrSudoDenied
		}
		if rec.PurposeScope != PurposeTier2Window {
			// Tier-3 single-use grants never cover Tier-2, and
			// unknown scopes fail closed.
			return ErrSudoDenied
		}
		return nil
	case Tier3ExportRotate:
		if rec == nil {
			return ErrSudoDenied
		}
		if strings.TrimSpace(opID) == "" {
			return ErrSudoDenied
		}
		if !recordBindingOK(rec, sessionID, tenant, sub) {
			return ErrSudoDenied
		}
		if !liveAt(rec, now) {
			return ErrSudoDenied
		}
		if rec.PurposeScope != Tier3Purpose(opID) {
			// Window grants never cover Tier-3; another op's
			// grant never covers this op. No carryover.
			return ErrSudoDenied
		}
		return nil
	default:
		return ErrSudoDenied
	}
}

// recordBindingOK checks the record is bound to the presenting
// session's server-derived identity.
func recordBindingOK(rec *SudoRecord, sessionID, tenant, sub string) bool {
	if rec == nil {
		return false
	}
	if rec.SessionID != sessionID || rec.Tenant != tenant || rec.Sub != sub {
		return false
	}
	if !validArm(rec.Arm) {
		return false
	}
	if rec.SteppedUpAt.IsZero() || rec.SudoExpiresAt.IsZero() {
		return false
	}
	return true
}

// liveAt reports whether the grant is live at now. Absolute TTL: the
// boundary (now == SudoExpiresAt) denies.
func liveAt(rec *SudoRecord, now time.Time) bool {
	if rec == nil || rec.SudoExpiresAt.IsZero() {
		return false
	}
	return now.Before(rec.SudoExpiresAt)
}

// ---------------------------------------------------------------------------
// Sealed server store: HMAC-tagged records keyed by rotating session id
// ---------------------------------------------------------------------------

// SudoStore is the server-side last-step-up record store. Records are
// sealed with HMAC-SHA256 under a server key: Load verifies the tag
// and fails closed on any tamper. Keyed by rotating session id, so
// RevokeSession (refresh-token reuse path) kills sudo grants alongside
// the session they rode on.
type SudoStore struct {
	mu       sync.Mutex
	key      []byte
	sealed   map[string][]byte
	consumed map[string]bool
}

// NewSudoStore builds a store sealed under key. An empty key fails
// closed (fail-closed construction: no key, no store).
func NewSudoStore(key []byte) (*SudoStore, error) {
	if len(key) == 0 {
		return nil, fmt.Errorf("sudo: store requires a non-empty sealing key")
	}
	return &SudoStore{
		key:      append([]byte(nil), key...),
		sealed:   make(map[string][]byte),
		consumed: make(map[string]bool),
	}, nil
}

// Grant seals and stores rec. A Tier-3 grant also clears any prior
// consumption marker for its (session, op) pair (fresh grant, fresh
// single use).
func (s *SudoStore) Grant(rec *SudoRecord) error {
	if s == nil || rec == nil {
		return ErrSudoDenied
	}
	if strings.TrimSpace(rec.SessionID) == "" {
		return ErrSudoDenied
	}
	sealed, err := s.seal(rec)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sealed[rec.SessionID] = sealed
	if strings.HasPrefix(rec.PurposeScope, PurposeTier3Prefix) {
		delete(s.consumed, consumeKey(rec.SessionID, strings.TrimPrefix(rec.PurposeScope, PurposeTier3Prefix)))
	}
	return nil
}

// Load verifies the seal and returns the record for sessionID.
// Tamper, unknown session, or any seal failure returns ErrSudoDenied
// (generic — a probe cannot tell "no grant" from "tampered grant").
func (s *SudoStore) Load(sessionID string) (*SudoRecord, error) {
	if s == nil || strings.TrimSpace(sessionID) == "" {
		return nil, ErrSudoDenied
	}
	s.mu.Lock()
	sealed, ok := s.sealed[sessionID]
	s.mu.Unlock()
	if !ok {
		return nil, ErrSudoDenied
	}
	return s.open(sealed)
}

// RevokeSession deletes the session's grant and its consumption marks.
// The refresh-token reuse path calls this when it kills the session:
// sudo dies with the session, never outlives it.
func (s *SudoStore) RevokeSession(sessionID string) {
	if s == nil || sessionID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sealed, sessionID)
	for k := range s.consumed {
		if strings.HasPrefix(k, sessionID+"\x00") {
			delete(s.consumed, k)
		}
	}
}

// AuthorizeTier3Op is the Tier-3 enforcement entry: load, authorize
// for exactly opID, and consume the grant atomically. A replay of the
// same opID denies (single-use); any other opID denies (no
// carryover). Tier-2 window grants never pass (purpose mismatch).
func (s *SudoStore) AuthorizeTier3Op(sessionID, tenant, sub, opID string, sessionValid bool, now time.Time) error {
	if s == nil {
		return ErrSudoDenied
	}
	if strings.TrimSpace(opID) == "" {
		return ErrSudoDenied
	}
	rec, err := s.Load(sessionID)
	if err != nil {
		return ErrSudoDenied
	}
	if err := Authorize(Tier3ExportRotate, sessionID, tenant, sub, opID, rec, sessionValid, now); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := consumeKey(sessionID, opID)
	if s.consumed[k] {
		return ErrSudoDenied
	}
	s.consumed[k] = true
	return nil
}

// consumeKey namespaces Tier-3 single-use marks by session + op.
func consumeKey(sessionID, opID string) string {
	return sessionID + "\x00" + opID
}

// seal HMAC-tags the record's canonical JSON.
func (s *SudoStore) seal(rec *SudoRecord) ([]byte, error) {
	body, err := json.Marshal(rec)
	if err != nil {
		return nil, ErrSudoDenied
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write(body)
	tag := mac.Sum(nil)
	env := map[string]string{
		"body": base64.StdEncoding.EncodeToString(body),
		"tag":  base64.StdEncoding.EncodeToString(tag),
	}
	return json.Marshal(env)
}

// open verifies the HMAC tag and decodes the record. Any failure —
// bad base64, bad JSON, tag mismatch, unknown arm, empty binding —
// denies generic.
func (s *SudoStore) open(sealed []byte) (*SudoRecord, error) {
	var env map[string]string
	if err := json.Unmarshal(sealed, &env); err != nil {
		return nil, ErrSudoDenied
	}
	bodyB64, ok1 := env["body"]
	tagB64, ok2 := env["tag"]
	if !ok1 || !ok2 {
		return nil, ErrSudoDenied
	}
	body, err := base64.StdEncoding.DecodeString(bodyB64)
	if err != nil {
		return nil, ErrSudoDenied
	}
	wantTag, err := base64.StdEncoding.DecodeString(tagB64)
	if err != nil {
		return nil, ErrSudoDenied
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write(body)
	if subtle.ConstantTimeCompare(mac.Sum(nil), wantTag) != 1 {
		return nil, ErrSudoDenied
	}
	var rec SudoRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		return nil, ErrSudoDenied
	}
	if !validArm(rec.Arm) || strings.TrimSpace(rec.SessionID) == "" {
		return nil, ErrSudoDenied
	}
	return &rec, nil
}

// ---------------------------------------------------------------------------
// Step-up endpoint guards: rate-limit + CSRF
// ---------------------------------------------------------------------------

// DefaultSudoStepUpRateWindow is the step-up attempt limiter window.
const DefaultSudoStepUpRateWindow = time.Minute

// DefaultSudoStepUpMaxPerWindow caps step-up attempts per session per
// window: high enough for legitimate ceremony retries (OPAQUE round
// trips fail on flaky networks), low enough to blunt credential
// stuffing against the step-up endpoint. Denial is the generic
// ErrSudoDenied — a stuffed probe learns nothing beyond refusal.
const DefaultSudoStepUpMaxPerWindow = 10

// SudoLimiter is a fixed-window per-key attempt limiter for the
// step-up endpoint. Non-positive max denies everything (fail-closed
// construction); a nil limiter allows everything (limit disabled —
// production wiring must pass non-nil).
type SudoLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	counts map[string]*sudoBucket
}

type sudoBucket struct {
	start time.Time
	count int
}

// NewSudoLimiter builds a limiter allowing max attempts per window per
// key. Non-positive window falls back to DefaultSudoStepUpRateWindow.
func NewSudoLimiter(max int, window time.Duration) *SudoLimiter {
	if window <= 0 {
		window = DefaultSudoStepUpRateWindow
	}
	return &SudoLimiter{max: max, window: window, counts: make(map[string]*sudoBucket)}
}

// Allow reports whether key may attempt a step-up, recording it.
func (l *SudoLimiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	if l.max <= 0 {
		return false
	}
	nowFn := l.now
	if nowFn == nil {
		nowFn = time.Now
	}
	cur := nowFn()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.counts[key]
	if !ok || cur.Sub(b.start) >= l.window {
		l.counts[key] = &sudoBucket{start: cur, count: 1}
		return true
	}
	if b.count >= l.max {
		return false
	}
	b.count++
	return true
}

// VerifySudoCSRF compares the step-up request's CSRF token against the
// session-bound expected token in constant time. An empty expected
// token denies (fail closed: no token issued, no step-up). The step-up
// endpoint rides the session cookie, so cookie-authed mutations need
// this synchronizer check; SameSite alone is not the whole defense.
func VerifySudoCSRF(provided, expected string) bool {
	if expected == "" {
		return false
	}
	if provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}
