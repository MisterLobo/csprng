package provisional

// The provisional-entry service (TKT-051c): issue → verify → session,
// with the enumeration posture, the attempt bound, and the read-only
// ceiling.
//
// Enumeration posture (ADR-025 §6:75, anchor no-enumeration; the
// authz/pii.go:100-102 dummy-path posture)
// -----------------------------------------------------------------
// Request, Verify, and Resend each return ONE uniform status + body
// for an address that exists and for one that does not. The existence
// check (ExistenceChecker) lives ONLY inside the send path: a
// non-existent address receives exactly the same work (code minted,
// record written, response rendered) and simply no send. The check's
// result is never allowed to reach the response, so no surface in
// this package can distinguish the two.
//
// Post-void uniformity (the load-bearing property)
// ------------------------------------------------
// When the attempt cap voids a record, the verify response must be
// BYTE-IDENTICAL to the wrong-code response — including the case
// where the record is now absent. The void must not become an oracle:
// if "code invalid, attempts remaining" differed from "code invalid,
// too many attempts", an attacker could enumerate live codes. So
// Verify collapses wrong-code, expired-record, absent-record,
// voided-record, and cooldown onto one response, and the cooldown is
// what keeps the void distinguishable from a fresh request only
// through identical work, never through a different body.
//
// Read-only ceiling (ADR-025 §7:81)
// ---------------------------------
// A provisional session may read discovery and nothing else.
// GuardWrite is the single gate: booking, PII writes, and payments
// are refused for every provisional session. The ceiling is
// CONSTRUCTIVE — the session struct carries no capability that could
// authorize a write, and GuardWrite is the only export that names
// them — and TestProvisionalSessionCannotWrite is the negative
// ADR-025 §7 requires.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/csprng/core/internal/authz"
)

// ErrStoreUnavailable is declared in store.go (see there).

// ExistenceChecker reports whether an address is known. Its ONLY
// consumer is the send path — the result is never surfaced.
//
// The production implementation is the anchor/tenant lookup; tests
// wire a stub. A nil checker means "no send" (the dev posture before
// SMTP lands): issuance and the uniform response are unaffected,
// which is exactly the point — the flow is dev-only in prod until the
// SMTP integration ticket lands.
type ExistenceChecker interface {
	Exists(ctx context.Context, tag string) (bool, error)
}

// Mailer delivers the code. Same seam shape as journey.EmailSender
// (journey/email.go:53-55), declared here as a port so this package
// stays import-light. Production wires the env-gated noop until SMTP
// lands (journey/email.go:8-17).
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// CooldownTTL is the verify-path cooldown engaged when a record is
// voided. 10 minutes, the same horizon as the code TTL: a voided
// visitor may request a fresh code after it lapses, and until then
// every verify takes the uniform wrong-code path. Issuance is NOT
// blocked by the cooldown — the per-email issuance rate limit that
// would bound resend churn is deferred to the SMTP integration ticket
// (see doc.go's deferral boundary).
const CooldownTTL = 10 * time.Minute

// Service is the provisional-entry service. All dependencies are
// interfaces: the store is Valkey in production and MemoryStore in
// tests; the indexer is the OpenBao Transit blind index; the mailer
// is the noop sender until SMTP lands.
type Service struct {
	Store   OTPStore
	Indexer BlindIndexer
	Exists  ExistenceChecker
	Mail    Mailer
	Now     func() time.Time
	NewID   func() (string, error)
	CodeTTL time.Duration
	SessTTL time.Duration
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) newID() (string, error) {
	if s.NewID != nil {
		return s.NewID()
	}
	return NewSessionID()
}

func (s *Service) codeTTL() time.Duration {
	if s.CodeTTL > 0 {
		return s.CodeTTL
	}
	return OTPCodeTTL
}

func (s *Service) sessTTL() time.Duration {
	if s.SessTTL > 0 {
		return s.SessTTL
	}
	return SessionTTL
}

// EntryResponse is the ONE response shape every entry-path call
// returns. Its fields are constants — no field of it may carry a
// value that differs between an existing and a non-existing address,
// between a wrong code and a voided record, or between a live and a
// cooldown path. TestEnumerationUniformity and
// TestOTPVerifyPostVoidIsIndistinguishable pin this.
type EntryResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// The uniform vocabulary. "sent" and "check" never name a code, an
// attempt count, or an existence claim.
const (
	statusSent  = "sent"
	statusCheck = "check"
	msgRequest  = "If that address can receive mail, a code is on its way."
	msgVerify   = "Enter the 6-digit code."
)

// requestResponse is the request/resend response.
func requestResponse() EntryResponse {
	return EntryResponse{Status: statusSent, Message: msgRequest}
}

// checkResponse is the verify response for EVERY outcome — correct,
// wrong, expired, absent, voided, cooldown. Verify returns the
// session only through its second value; the body is identical either
// way, so the body is never the oracle.
func checkResponse() EntryResponse {
	return EntryResponse{Status: statusCheck, Message: msgVerify}
}

// Request mints a code for email and (conditionally) sends it.
//
// The work is identical for an existing and a non-existent address:
// fold, blind-index, mint code, mint session ID, write the record,
// render the response. Only the send differs, and only inside the
// send path.
//
// An existing live record is REPLACED (same tag ⇒ same key): a resend
// reuses the slot rather than accumulating records, so the attempt
// budget and the TTL both restart with the new code. That is the
// deliberate price of not having the deferred per-email issuance
// limit — recorded in doc.go.
func (s *Service) Request(ctx context.Context, email string) (EntryResponse, error) {
	tag, err := s.tagFor(ctx, email)
	if err != nil {
		return EntryResponse{}, err
	}
	now := s.now()

	code, err := GenerateOTP()
	if err != nil {
		return EntryResponse{}, err
	}
	sessionID, err := s.newID()
	if err != nil {
		return EntryResponse{}, err
	}

	rec := OTPRecord{
		Tag:       tag,
		CodeHash:  hashCode(code),
		IssuedAt:  now,
		ExpiresAt: now.Add(s.codeTTL()),
		SessionID: sessionID,
	}
	blob, err := encodeRecord(rec)
	if err != nil {
		return EntryResponse{}, err
	}
	if err := s.Store.Set(ctx, OTPKey(tag), blob, s.codeTTL()); err != nil {
		return EntryResponse{}, fmt.Errorf("%w: set otp record: %v", ErrStoreUnavailable, err)
	}

	// The send path — the ONLY place existence is consulted.
	if err := s.send(ctx, email, tag, code); err != nil {
		// A send failure is not surfaced: the uniform response
		// stands, and the record's TTL bounds the residue.
		// (The noop sender never fails; a real SMTP failure here
		// is the SMTP ticket's concern.)
		_ = err
	}
	return requestResponse(), nil
}

// Resend is Request: the same code path, the same uniform response.
// Keeping it a distinct name costs nothing and documents the flow.
func (s *Service) Resend(ctx context.Context, email string) (EntryResponse, error) {
	return s.Request(ctx, email)
}

// send delivers the code to a known address only. The existence check
// lives here and nowhere else (ADR-025 §6:75).
func (s *Service) send(ctx context.Context, email, tag, code string) error {
	if s.Exists == nil || s.Mail == nil {
		return nil // dev posture: no send, identical work, uniform response
	}
	known, err := s.Exists.Exists(ctx, tag)
	if err != nil {
		return fmt.Errorf("provisional: existence check: %w", err)
	}
	if !known {
		// Dummy path: the non-existent address gets identical
		// work (the code was already minted and the record
		// already written) and no send. The response is the
		// requestResponse rendered above either way.
		return nil
	}
	return s.Mail.Send(ctx, email, "Your sign-in code", "Your code is "+code+". It expires in 10 minutes.")
}

// Verify checks a code and returns the provisional session on
// success.
//
// Every failure — wrong code, expired record, absent record, voided
// record, cooldown — returns checkResponse() with an empty session.
// The responses are byte-identical by construction (same constants),
// so no failure mode is an oracle.
//
// On the 6th attempt (Attempts == OTPMaxAttempts before increment):
// the record is deleted, the cooldown is engaged, and the response is
// still checkResponse(). The void is invisible.
func (s *Service) Verify(ctx context.Context, email, code string) (EntryResponse, string, error) {
	tag, err := s.tagFor(ctx, email)
	if err != nil {
		return checkResponse(), "", nil
	}
	now := s.now()

	blob, found, err := s.Store.Get(ctx, OTPKey(tag))
	if err != nil {
		// Fail closed: a store outage reads as the uniform
		// wrong-code response, never as a distinct error the
		// caller could act on (that would be an oracle).
		return checkResponse(), "", nil
	}
	if !found {
		return checkResponse(), "", nil
	}
	var rec OTPRecord
	if err := decodeRecord(blob, &rec); err != nil {
		return checkResponse(), "", nil
	}
	if rec.Expired(now) {
		_ = s.Store.Del(ctx, OTPKey(tag))
		return checkResponse(), "", nil
	}
	if rec.exhausted() {
		// Defensive: a voided record should already be deleted.
		// If one is ever observed live, void it here too.
		_ = s.Store.Del(ctx, OTPKey(tag))
		_ = s.Store.Set(ctx, CooldownKey(tag), []byte("1"), CooldownTTL)
		return checkResponse(), "", nil
	}

	if !rec.MatchesCode(code) {
		rec.Attempts++
		if rec.exhausted() {
			// Void: delete the record and engage the cooldown.
			// The response stays checkResponse() — the void
			// must not become an oracle.
			_ = s.Store.Del(ctx, OTPKey(tag))
			_ = s.Store.Set(ctx, CooldownKey(tag), []byte("1"), CooldownTTL)
			return checkResponse(), "", nil
		}
		blob, err := encodeRecord(rec)
		if err != nil {
			return checkResponse(), "", nil
		}
		// Rewrite with the remaining TTL so the window is not
		// extended by a failed attempt.
		remaining := rec.ExpiresAt.Sub(now)
		_ = s.Store.Set(ctx, OTPKey(tag), blob, remaining)
		return checkResponse(), "", nil
	}

	// Success: consume the record (a consumed code must not be
	// replayable within its TTL) and activate the session.
	if err := s.Store.Del(ctx, OTPKey(tag)); err != nil {
		return checkResponse(), "", nil
	}
	sess := SessionRecord{Tag: tag, IssuedAt: now, ExpiresAt: now.Add(s.sessTTL())}
	sblob, err := encodeRecord(sess)
	if err != nil {
		return checkResponse(), "", nil
	}
	if err := s.Store.Set(ctx, SessionKey(rec.SessionID), sblob, s.sessTTL()); err != nil {
		return checkResponse(), "", nil
	}
	return checkResponse(), rec.SessionID, nil
}

// LookupSession resolves a session ID to its record. A session that
// is absent or expired is not found — no error, no distinct code.
func (s *Service) LookupSession(ctx context.Context, sessionID string) (SessionRecord, bool, error) {
	blob, found, err := s.Store.Get(ctx, SessionKey(sessionID))
	if err != nil {
		return SessionRecord{}, false, fmt.Errorf("%w: get session: %v", ErrStoreUnavailable, err)
	}
	if !found {
		return SessionRecord{}, false, nil
	}
	var rec SessionRecord
	if err := decodeRecord(blob, &rec); err != nil {
		return SessionRecord{}, false, err
	}
	if !s.now().Before(rec.ExpiresAt) {
		_ = s.Store.Del(ctx, SessionKey(sessionID))
		return SessionRecord{}, false, nil
	}
	return rec, true, nil
}

// WriteAction names the three write classes ADR-025 §7 forbids a
// provisional session from reaching.
type WriteAction string

const (
	WriteBooking WriteAction = "booking"
	WritePII     WriteAction = "pii"
	WritePayment WriteAction = "payment"
)

// ErrCeilingViolation is returned when a provisional session attempts
// a forbidden write.
var ErrCeilingViolation = errors.New("provisional: read-only ceiling: write refused")

// GuardWrite is the read-only ceiling (ADR-025 §7:81). Every
// provisional-session caller routes its write intent through this
// gate before doing anything else; booking, PII writes, and payments
// are refused unconditionally. The gate is deliberately trivial — the
// ceiling is structural (the session carries no write capability),
// and this method exists so the refusal is a named, testable seam
// rather than an accident of what the session struct lacks.
func (s *Service) GuardWrite(_ context.Context, _ SessionRecord, action WriteAction) error {
	switch action {
	case WriteBooking, WritePII, WritePayment:
		return ErrCeilingViolation
	default:
		return fmt.Errorf("provisional: unknown write action %q", action)
	}
}

// ConsumeSession destroys a provisional session at enrollment
// completion and rotates the session ID.
//
// "After upgrade, the OTP record + provisional session are ACTIVELY
// deleted at enrollment completion (consumed code must not be
// replayable within its TTL)." The OTP record was already consumed at
// verify (deleted on success); this deletes the session itself, and
// the NEW session ID handed to the enrolled user is minted fresh
// (NewSessionID), never the provisional one — so the pre-enrollment
// ID is not a handle on the enrolled session.
func (s *Service) ConsumeSession(ctx context.Context, sessionID string) error {
	return s.Store.Del(ctx, SessionKey(sessionID))
}

// tagFor folds and blind-indexes an email. The fold is
// authz.NormalizeEmail (authz/subject.go:74-76) so the tag agrees
// byte-for-byte with the enrollment/backfill tags; the indexer is the
// OpenBao Transit blind index (authz/pii.go:53-66).
func (s *Service) tagFor(ctx context.Context, email string) (string, error) {
	if s.Indexer == nil {
		return "", fmt.Errorf("%w: blind indexer unconfigured", ErrStoreUnavailable)
	}
	tag, err := s.Indexer.BlindIndexEmailLookup(ctx, authz.NormalizeEmail(email))
	if err != nil {
		return "", fmt.Errorf("%w: blind index: %v", ErrStoreUnavailable, err)
	}
	if tag == "" {
		return "", fmt.Errorf("%w: blind index returned empty tag", ErrStoreUnavailable)
	}
	return tag, nil
}

func decodeRecord(blob []byte, v any) error {
	if err := json.Unmarshal(blob, v); err != nil {
		return fmt.Errorf("provisional: decode record: %w", err)
	}
	return nil
}
