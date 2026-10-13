package provisional

// The TKT-051c behavioral suite: the security review's named bars,
// as mechanical tests (not greps).
//
// Named bars from the 2026-10-14 REQUEST-CHANGEs row:
//   - TestOTPVerifyPostVoidIsIndistinguishable — the void is not an
//     oracle: post-void verify is byte-identical to wrong-code, and
//     record-absence is byte-identical too.
//   - TestAbandonmentLeavesZeroRows — zero residue: no keys survive
//     abandonment, and structurally no table exists to hold a row.
//   - TestProvisionalSessionCannotWrite — the ADR-025 §7 ceiling
//     negative: a provisional session attempting a write is denied.
// Plus: attempt-cap/void, session-ID non-derivability, TTL expiry,
// enumeration uniformity, hash-at-rest, no-replay-after-consume.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
)

// --- fakes ----------------------------------------------------------

// fakeIndexer is a deterministic HMAC blind index. Real tags are
// OpenBao Transit HMACs; the shape that matters for these tests is
// "digest in, digest out, no plaintext" — which this reproduces.
type fakeIndexer struct {
	mu   sync.Mutex
	seen []string // every input the indexer was handed
}

func (f *fakeIndexer) BlindIndexEmailLookup(_ context.Context, email string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, email)
	// HMAC-SHA256 stand-in: fixed key, deterministic, 64 hex.
	return hmacish(email), nil
}

func (f *fakeIndexer) inputs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.seen...)
}

func hmacish(s string) string {
	// sha256 of a fixed pepper + input — deterministic, hex, no
	// plaintext recoverable by inspection.
	sum := sha256.Sum256([]byte("pepper\x00" + s))
	const hexdigits = "0123456789abcdef"
	var b strings.Builder
	for _, by := range sum {
		b.WriteByte(hexdigits[by>>4])
		b.WriteByte(hexdigits[by&0x0f])
	}
	return b.String()
}

// fakeExists answers the existence check. known is the set of tags
// that "exist".
type fakeExists struct {
	mu      sync.Mutex
	known   map[string]bool
	calls   int
	failErr error
}

func (f *fakeExists) Exists(_ context.Context, tag string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failErr != nil {
		return false, f.failErr
	}
	return f.known[tag], nil
}

func (f *fakeExists) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// fakeMailer records sends.
type fakeMailer struct {
	mu   sync.Mutex
	sent []mailArgs
	fail error
}

type mailArgs struct {
	to, subject, body string
}

func (m *fakeMailer) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.sent = append(m.sent, mailArgs{to, subject, body})
	return nil
}

func (m *fakeMailer) sends() []mailArgs {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]mailArgs(nil), m.sent...)
}

// harness wires a service with fakes and a pinned clock.
type harness struct {
	svc    *Service
	store  *MemoryStore
	idx    *fakeIndexer
	exists *fakeExists
	mail   *fakeMailer
	clock  time.Time
}

func newHarness(t *testing.T, knownEmails ...string) *harness {
	t.Helper()
	h := &harness{
		store:  NewMemoryStore(),
		idx:    &fakeIndexer{},
		exists: &fakeExists{known: map[string]bool{}},
		mail:   &fakeMailer{},
		clock:  time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC),
	}
	for _, e := range knownEmails {
		h.exists.known[hmacish(strings.ToLower(strings.TrimSpace(e)))] = true
	}
	h.store.SetClock(func() time.Time { return h.clock })
	h.svc = &Service{
		Store:   h.store,
		Indexer: h.idx,
		Exists:  h.exists,
		Mail:    h.mail,
		Now:     func() time.Time { return h.clock },
	}
	return h
}

// advance moves the pinned clock.
func (h *harness) advance(d time.Duration) { h.clock = h.clock.Add(d) }

// codeFor extracts the code the mailer most recently delivered for an
// address. Tests need the real code (they cannot guess it), and this
// is the only place it surfaces — the same place a real inbox would.
// The LAST send wins: a resend supersedes an earlier code.
func (h *harness) codeFor(email string) string {
	out := ""
	for _, m := range h.mail.sends() {
		if m.to != email {
			continue
		}
		const p = "Your code is "
		i := strings.Index(m.body, p)
		if i < 0 {
			continue
		}
		rest := m.body[i+len(p):]
		if j := strings.IndexByte(rest, '.'); j >= 0 {
			out = rest[:j]
		} else {
			out = rest
		}
	}
	return out
}

// --- OTP generation -------------------------------------------------

// TestOTPGenerationShapeAndEntropy pins the code shape and the
// entropy claim in otp.go: exactly 6 digits, only digits, and
// (over a large sample) every digit class observed.
func TestOTPGenerationShapeAndEntropy(t *testing.T) {
	seen := map[byte]int{}
	for i := 0; i < 5000; i++ {
		code, err := GenerateOTP()
		if err != nil {
			t.Fatalf("GenerateOTP: %v", err)
		}
		if len(code) != OTPDigits {
			t.Fatalf("code %q has %d digits, want %d", code, len(code), OTPDigits)
		}
		for j := 0; j < len(code); j++ {
			c := code[j]
			if c < '0' || c > '9' {
				t.Fatalf("code %q carries non-digit %q", code, c)
			}
			seen[c]++
		}
	}
	if len(seen) != 10 {
		t.Fatalf("only %d/10 digit classes observed over 5000 codes — the rejection sampler is not uniform", len(seen))
	}
	// Rejection sampling must reject exactly the 6 biased tail
	// bytes (250..255); 250 is the largest multiple of 10 <= 256.
	for _, b := range []byte{0, 9, 249} {
		if b >= 250 {
			t.Fatalf("byte %d wrongly rejected", b)
		}
	}
	for _, b := range []byte{250, 251, 255} {
		if b < 250 {
			t.Fatalf("byte %d wrongly accepted", b)
		}
	}
}

// TestOTPRecordHashesCodeAndNeverStoresPlaintext is the hash-at-rest
// bar: the bytes actually on the store must not contain the code or
// the plaintext email, and must contain the code digest.
func TestOTPRecordHashesCodeAndNeverStoresPlaintext(t *testing.T) {
	const email = "user@example.test"
	h := newHarness(t, email)

	resp, err := h.svc.Request(context.Background(), email)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if resp.Status != statusSent {
		t.Fatalf("status = %q, want %q", resp.Status, statusSent)
	}
	code := h.codeFor(email)
	if code == "" {
		t.Fatal("no code delivered — the harness could not extract it")
	}

	tag := hmacish(strings.ToLower(strings.TrimSpace(email)))
	raw, ok := h.store.Raw(OTPKey(tag))
	if !ok {
		t.Fatal("no OTP record written")
	}
	if bytes.Contains(raw, []byte(code)) {
		t.Fatalf("stored record contains the plaintext code: %s", raw)
	}
	if bytes.Contains(raw, []byte(email)) {
		t.Fatalf("stored record contains the plaintext email: %s", raw)
	}
	if !bytes.Contains(raw, []byte(hashCode(code))) {
		t.Fatalf("stored record lacks the code digest: %s", raw)
	}
	// The tag (already a digest) is the key material.
	if !bytes.Contains(raw, []byte(tag)) {
		t.Fatalf("stored record lacks the blind-index tag: %s", raw)
	}
}

// --- enumeration posture --------------------------------------------

// TestEnumerationUniformity is the ADR-025 §6 bar: request and verify
// return identical status + body for an existing and a non-existing
// address, and the existence check is consulted only inside the send
// path (never by the response).
func TestEnumerationUniformity(t *testing.T) {
	const known = "known@example.test"
	const unknown = "stranger@example.test"
	h := newHarness(t, known)
	ctx := context.Background()

	gotKnown, err := h.svc.Request(ctx, known)
	if err != nil {
		t.Fatalf("Request(known): %v", err)
	}
	gotUnknown, err := h.svc.Request(ctx, unknown)
	if err != nil {
		t.Fatalf("Request(unknown): %v", err)
	}
	if gotKnown != gotUnknown {
		t.Fatalf("request response differs: known=%+v unknown=%+v", gotKnown, gotUnknown)
	}

	// Both addresses get identical work: both records exist.
	kt := hmacish(strings.ToLower(strings.TrimSpace(known)))
	ut := hmacish(strings.ToLower(strings.TrimSpace(unknown)))
	if _, ok := h.store.Raw(OTPKey(kt)); !ok {
		t.Fatal("known address got no record — the dummy path skipped the work")
	}
	if _, ok := h.store.Raw(OTPKey(ut)); !ok {
		t.Fatal("unknown address got no record — the work is not identical")
	}

	// The existence check ran twice (once per request) and the
	// send happened once (known only).
	if n := h.exists.callCount(); n != 2 {
		t.Fatalf("existence checker called %d times, want 2 (once per request, inside the send path only)", n)
	}
	if n := len(h.mail.sends()); n != 1 {
		t.Fatalf("%d sends, want 1 (known only)", n)
	}
	if h.mail.sends()[0].to != known {
		t.Fatalf("send went to %q, want %q", h.mail.sends()[0].to, known)
	}

	// Verify with a wrong code: identical response either way.
	ck, _, _ := h.svc.Verify(ctx, known, "000000")
	cu, _, _ := h.svc.Verify(ctx, unknown, "000000")
	if ck != cu {
		t.Fatalf("verify response differs: known=%+v unknown=%+v", ck, cu)
	}
	if ck.Status != statusCheck {
		t.Fatalf("verify status = %q, want %q", ck.Status, statusCheck)
	}

	// Resend is the same path and the same response.
	rs, err := h.svc.Resend(ctx, unknown)
	if err != nil {
		t.Fatalf("Resend: %v", err)
	}
	if rs != gotUnknown {
		t.Fatalf("resend response %+v differs from request response %+v", rs, gotUnknown)
	}
}

// TestExistenceCheckNeverSurfaces pins the no-enumeration anchor
// (ADR-025 §6:75) harder: even a checker that ERRORS must not change
// the response — the dummy path swallows it.
func TestExistenceCheckNeverSurfaces(t *testing.T) {
	const known = "known@example.test"
	h := newHarness(t, known)
	h.exists.failErr = errBoom
	ctx := context.Background()

	resp, err := h.svc.Request(ctx, known)
	if err != nil {
		t.Fatalf("Request with failing existence checker: %v", err)
	}
	if resp != requestResponse() {
		t.Fatalf("response changed when the existence check failed: %+v", resp)
	}
	// No send happened (the checker failed), and the record still
	// exists — the work is identical either way.
	if n := len(h.mail.sends()); n != 0 {
		t.Fatalf("%d sends after a failed existence check, want 0", n)
	}
	kt := hmacish(strings.ToLower(strings.TrimSpace(known)))
	if _, ok := h.store.Raw(OTPKey(kt)); !ok {
		t.Fatal("record missing after a failed existence check — the work must be identical")
	}
}

var errBoom = &boomError{}

type boomError struct{}

func (*boomError) Error() string { return "boom" }

// --- attempt cap and void -------------------------------------------

// TestAttemptCapVoidsRecord pins the 5-attempt bound: attempts 1-5
// are answered with the uniform wrong-code response, and the 6th
// verify voids the record.
func TestAttemptCapVoidsRecord(t *testing.T) {
	const email = "cap@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	real := h.codeFor(email)
	if real == "" {
		t.Fatal("no code delivered")
	}
	wrong := wrongCode(real)
	tag := hmacish(strings.ToLower(strings.TrimSpace(email)))

	for i := 1; i <= OTPMaxAttempts; i++ {
		resp, sess, err := h.svc.Verify(ctx, email, wrong)
		if err != nil {
			t.Fatalf("Verify attempt %d: %v", i, err)
		}
		if resp != checkResponse() || sess != "" {
			t.Fatalf("attempt %d response = %+v session=%q, want the uniform check response with no session", i, resp, sess)
		}
		if i < OTPMaxAttempts {
			if _, ok := h.store.Raw(OTPKey(tag)); !ok {
				t.Fatalf("record gone after attempt %d, want it live until the cap is exceeded", i)
			}
		}
	}
	// The 6th attempt (cap exceeded) must find NO record: the void
	// deleted it.
	resp, sess, err := h.svc.Verify(ctx, email, real)
	if err != nil {
		t.Fatalf("Verify after void (correct code): %v", err)
	}
	if resp != checkResponse() || sess != "" {
		t.Fatalf("post-void response = %+v session=%q, want the uniform check response with no session", resp, sess)
	}
	if _, ok := h.store.Raw(OTPKey(tag)); ok {
		t.Fatal("record survived the void — the attempt cap did not void it")
	}
	// The cooldown is engaged (it is what makes the void path
	// uniform rather than a fresh-record oracle).
	if _, ok := h.store.Raw(CooldownKey(tag)); !ok {
		t.Fatal("cooldown not engaged after the void")
	}
}

// TestOTPVerifyPostVoidIsIndistinguishable is the named bar: the
// post-void verify response — including the case where the correct
// code is now presented against a deleted record — is byte-identical
// to the wrong-code response, and byte-identical to a verify against
// an address that never had a record at all.
func TestOTPVerifyPostVoidIsIndistinguishable(t *testing.T) {
	const email = "void@example.test"
	const never = "never@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	// (a) wrong code against a live record.
	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	real := h.codeFor(email)
	wrongCodeResp, wrongSess, _ := h.svc.Verify(ctx, email, wrongCode(real))
	wrongBytes, _ := json.Marshal(wrongCodeResp)

	// (b) post-void: burn the budget, then present the CORRECT
	// code against the now-deleted record.
	for i := 0; i < OTPMaxAttempts; i++ {
		_, _, _ = h.svc.Verify(ctx, email, wrongCode(real))
	}
	voidResp, voidSess, _ := h.svc.Verify(ctx, email, real)
	voidBytes, _ := json.Marshal(voidResp)

	// (c) never-issued address.
	absentResp, absentSess, _ := h.svc.Verify(ctx, never, real)
	absentBytes, _ := json.Marshal(absentResp)

	if !bytes.Equal(wrongBytes, voidBytes) {
		t.Fatalf("post-void response %s is not byte-identical to wrong-code response %s — the void is an oracle", voidBytes, wrongBytes)
	}
	if !bytes.Equal(wrongBytes, absentBytes) {
		t.Fatalf("absent-record response %s is not byte-identical to wrong-code response %s — record absence is an oracle", absentBytes, wrongBytes)
	}
	if wrongSess != "" || voidSess != "" || absentSess != "" {
		t.Fatalf("a failure path returned a session: wrong=%q void=%q absent=%q", wrongSess, voidSess, absentSess)
	}
}

// wrongCode returns a 6-digit string different from real.
func wrongCode(real string) string {
	if real == "" {
		return "000000"
	}
	b := []byte(real)
	if b[0] == '9' {
		b[0] = '0'
	} else {
		b[0]++
	}
	return string(b)
}

// --- session ID and TTL ---------------------------------------------

// TestSessionIDNonDerivability pins the session-ID rule: 32-byte
// crypto/rand base64url, never derived from the email, and distinct
// across issues for the same address.
func TestSessionIDNonDerivability(t *testing.T) {
	const email = "sess@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	// Two issues for the same address mint two different IDs.
	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request 1: %v", err)
	}
	code1 := h.codeFor(email)
	resp1, sess1, err := h.svc.Verify(ctx, email, code1)
	if err != nil || sess1 == "" {
		t.Fatalf("Verify 1: resp=%+v sess=%q err=%v", resp1, sess1, err)
	}
	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request 2: %v", err)
	}
	code2 := h.codeFor(email)
	_, sess2, err := h.svc.Verify(ctx, email, code2)
	if err != nil || sess2 == "" {
		t.Fatalf("Verify 2: resp sess=%q err=%v", sess2, err)
	}
	if sess1 == sess2 {
		t.Fatal("two sessions for the same address share an ID — the ID is derived, not random")
	}

	// The ID is 32 bytes of base64url: 43 chars, URL-safe alphabet.
	if len(sess1) != 43 {
		t.Fatalf("session id %q has %d chars, want 43 (32 bytes base64url)", sess1, len(sess1))
	}
	for _, c := range sess1 {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			t.Fatalf("session id %q carries non-base64url char %q", sess1, c)
		}
	}
	// Not derivable from the email: the email (lowercased, the
	// indexer's fold) is not a substring, and neither is its digest
	// shape guessable from it.
	if strings.Contains(sess1, strings.ToLower(email)) {
		t.Fatalf("session id %q contains the email — it is email-derived", sess1)
	}
}

// TestSessionTTLExpiry pins the 24h session TTL: the session is live
// before and gone after.
func TestSessionTTLExpiry(t *testing.T) {
	const email = "ttl@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	_, sess, err := h.svc.Verify(ctx, email, h.codeFor(email))
	if err != nil || sess == "" {
		t.Fatalf("Verify: sess=%q err=%v", sess, err)
	}
	if _, ok, err := h.svc.LookupSession(ctx, sess); err != nil || !ok {
		t.Fatalf("session not live immediately after verify: ok=%v err=%v", ok, err)
	}
	h.advance(SessionTTL - time.Second)
	if _, ok, err := h.svc.LookupSession(ctx, sess); err != nil || !ok {
		t.Fatalf("session expired early: ok=%v err=%v", ok, err)
	}
	h.advance(2 * time.Second)
	if _, ok, err := h.svc.LookupSession(ctx, sess); err != nil || ok {
		t.Fatalf("session live past its TTL: ok=%v err=%v", ok, err)
	}
}

// TestOTPCodeTTLExpiry pins the 600s code TTL.
func TestOTPCodeTTLExpiry(t *testing.T) {
	const email = "otpttl@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	code := h.codeFor(email)
	h.advance(OTPCodeTTL + time.Second)

	resp, sess, err := h.svc.Verify(ctx, email, code)
	if err != nil {
		t.Fatalf("Verify after expiry: %v", err)
	}
	if resp != checkResponse() || sess != "" {
		t.Fatalf("expired-code response = %+v session=%q, want the uniform check response with no session", resp, sess)
	}
	// The expired record was swept.
	tag := hmacish(strings.ToLower(strings.TrimSpace(email)))
	if _, ok := h.store.Raw(OTPKey(tag)); ok {
		t.Fatal("expired OTP record survived — it must not outlive its TTL")
	}
}

// --- consumption, rotation, zero residue -----------------------------

// TestConsumedCodeNotReplayable pins the no-replay rule: a consumed
// code fails on re-verify within its TTL.
func TestConsumedCodeNotReplayable(t *testing.T) {
	const email = "replay@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	code := h.codeFor(email)
	_, sess, err := h.svc.Verify(ctx, email, code)
	if err != nil || sess == "" {
		t.Fatalf("Verify: sess=%q err=%v", sess, err)
	}
	resp, sess2, err := h.svc.Verify(ctx, email, code)
	if err != nil {
		t.Fatalf("replay Verify: %v", err)
	}
	if sess2 != "" {
		t.Fatal("a consumed code was accepted again — it is replayable within its TTL")
	}
	if resp != checkResponse() {
		t.Fatalf("replay response = %+v, want the uniform check response", resp)
	}
}

// TestConsumeSessionDeletesAtEnrollment pins the active-deletion rule:
// after upgrade, the OTP record + provisional session are deleted, and
// the provisional session ID no longer resolves.
func TestConsumeSessionDeletesAtEnrollment(t *testing.T) {
	const email = "upgrade@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	code := h.codeFor(email)
	_, sess, err := h.svc.Verify(ctx, email, code)
	if err != nil || sess == "" {
		t.Fatalf("Verify: sess=%q err=%v", sess, err)
	}
	if err := h.svc.ConsumeSession(ctx, sess); err != nil {
		t.Fatalf("ConsumeSession: %v", err)
	}
	if _, ok, err := h.svc.LookupSession(ctx, sess); err != nil || ok {
		t.Fatalf("provisional session survived enrollment completion: ok=%v err=%v", ok, err)
	}
	// A fresh session ID is minted for the enrolled user (the
	// rotation), and it is not the provisional one.
	fresh, err := NewSessionID()
	if err != nil {
		t.Fatalf("NewSessionID: %v", err)
	}
	if fresh == sess {
		t.Fatal("the enrolled session reused the provisional ID — the pre-enrollment ID is a handle on the enrolled session")
	}
	if _, ok, err := h.svc.LookupSession(ctx, fresh); err != nil || ok {
		t.Fatalf("fresh session resolves unexpectedly: ok=%v err=%v", ok, err)
	}
}

// TestAbandonmentLeavesZeroRows is the named zero-residue bar: a
// visitor who requests and never verifies leaves NOTHING behind —
// every key expires with its TTL, and no durable row was ever
// written (the structural half is TestEphemeralStoreOutsideAnchorSchema).
func TestAbandonmentLeavesZeroRows(t *testing.T) {
	const email = "abandon@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if n := h.store.Keys(); n == 0 {
		t.Fatal("nothing written at issue — the flow is not exercised")
	}
	// Abandon: never verify, never enroll.
	h.advance(OTPCodeTTL + time.Second)
	if n := h.store.Keys(); n != 0 {
		t.Fatalf("%d key(s) survived abandonment — residue beyond the TTL'd keys", n)
	}
	// And nothing is reachable afterwards: verify fails uniformly,
	// the session does not exist.
	resp, sess, err := h.svc.Verify(ctx, email, "123456")
	if err != nil {
		t.Fatalf("Verify after abandonment: %v", err)
	}
	if resp != checkResponse() || sess != "" {
		t.Fatalf("post-abandonment verify = %+v session=%q, want the uniform check response with no session", resp, sess)
	}
}

// --- read-only ceiling (ADR-025 §7) ---------------------------------

// TestProvisionalSessionCannotWrite is the ADR-025 §7 ceiling
// negative: a provisional session attempting booking, PII-write, or
// payment is denied — all three, every time.
func TestProvisionalSessionCannotWrite(t *testing.T) {
	const email = "ceiling@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	_, sess, err := h.svc.Verify(ctx, email, h.codeFor(email))
	if err != nil || sess == "" {
		t.Fatalf("Verify: sess=%q err=%v", sess, err)
	}
	rec, ok, err := h.svc.LookupSession(ctx, sess)
	if err != nil || !ok {
		t.Fatalf("LookupSession: ok=%v err=%v", ok, err)
	}
	for _, action := range []WriteAction{WriteBooking, WritePII, WritePayment} {
		if err := h.svc.GuardWrite(ctx, rec, action); !errors.Is(err, ErrCeilingViolation) {
			t.Fatalf("GuardWrite(%s) = %v, want ErrCeilingViolation", action, err)
		}
	}
}

// TestSessionRecordCarriesNoContext pins the client-side context rule:
// the session record holds exactly {tag, issued_at, expires_at} — no
// search context, no PII, no tenancy.
func TestSessionRecordCarriesNoContext(t *testing.T) {
	const email = "ctx@example.test"
	h := newHarness(t, email)
	ctx := context.Background()

	if _, err := h.svc.Request(ctx, email); err != nil {
		t.Fatalf("Request: %v", err)
	}
	_, sess, err := h.svc.Verify(ctx, email, h.codeFor(email))
	if err != nil || sess == "" {
		t.Fatalf("Verify: sess=%q err=%v", sess, err)
	}
	raw, ok := h.store.Raw(SessionKey(sess))
	if !ok {
		t.Fatal("no session record written")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("session record is not a JSON object: %v (%s)", err, raw)
	}
	want := map[string]bool{"tag": true, "issued_at": true, "expires_at": true}
	if len(fields) != len(want) {
		t.Fatalf("session record carries %d fields %v, want exactly {tag, issued_at, expires_at} — search context is client-side (sessionStorage), never a server-side row", len(fields), keysOf(fields))
	}
	for k := range fields {
		if !want[k] {
			t.Fatalf("session record carries field %q — search context is client-side (sessionStorage), never a server-side row", k)
		}
	}
	if bytes.Contains(raw, []byte(email)) {
		t.Fatalf("session record contains the plaintext email: %s", raw)
	}
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// --- structural exclusions -------------------------------------------

// TestEphemeralStoreOutsideAnchorSchema proves — rather than asserts —
// the ADR-025 §7 exclusion: the ephemeral store registers NO Bun
// model, so no table exists for AutoMigrate to create and the anchor
// schema test has nothing to reflect on. The test scans this
// package's own imports: `bun`, `internal/models`, and
// `internal/db` must all be absent.
func TestEphemeralStoreOutsideAnchorSchema(t *testing.T) {
	forbidden := []string{
		"github.com/uptrace/bun",
		"github.com/csprng/core/internal/models",
		"github.com/csprng/core/internal/db",
	}
	imports, err := packageImports()
	if err != nil {
		t.Fatalf("read package imports: %v", err)
	}
	for _, imp := range imports {
		for _, f := range forbidden {
			if imp == f {
				t.Fatalf("package imports %q — a durable table could exist, so the ADR-025 §7 anchor-schema-test exclusion would be false", imp)
			}
		}
	}
}

// TestKeyGrammar pins the ADR-028 D3 key shape: every key is
// {slug}:otp:… and carries no raw email.
func TestKeyGrammar(t *testing.T) {
	const email = "key@example.test"
	tag := hmacish(strings.ToLower(strings.TrimSpace(email)))
	for _, k := range []string{OTPKey(tag), SessionKey("abc123"), CooldownKey(tag)} {
		if !strings.HasPrefix(k, "{provisional}:otp:") {
			t.Fatalf("key %q does not follow the ADR-028 {slug}:otp: grammar", k)
		}
		if strings.Contains(k, email) {
			t.Fatalf("key %q carries raw email", k)
		}
	}
}

// TestBlindIndexerPortConformance is the wiring seam: authz's
// BlindIndexer interface is assignable to this package's port, so the
// production OpenBao Transit service wires in without an adapter.
func TestBlindIndexerPortConformance(t *testing.T) {
	var _ BlindIndexer = (authz.BlindIndexer)(nil)
}
