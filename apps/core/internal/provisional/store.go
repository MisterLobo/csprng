package provisional

// The ephemeral store (TKT-051c): TTL'd Valkey keys carrying the OTP
// record and the provisional session, with an in-memory stand-in for
// tests.
//
// ADR-025 §7 (`docs/adr/ADR-025-tenant-isolated-identity.md:81`): "The
// ephemeral store class is memory/Valkey with TTL, excluded from the
// anchor schema test; no persistent row (`users`/anchor/membership, no
// OTP store beyond its TTL) is written before enrollment, and
// abandonment evaporates."
//
// Production must be Valkey: a per-process map cannot be shared across
// replicas, so an in-memory OTP store would let a replica that never
// saw the write serve a verify, and — worse — would let an attacker
// route retries to the replica that has no record and observe the
// difference. ADR-023 rejected a shared in-memory cache for exactly
// this reason (`ADR-023:135`). MemoryStore below is therefore
// TEST-ONLY (the availability/memory_store.go precedent).
//
// Key grammar (ADR-028 D3, `docs/adr/ADR-028-rate-limit-counter-dimensions.md:111`):
// every key is `{slug}:otp:…`. No tenant exists pre-enrollment, so
// the family runs under the platform slug `provisional` — the single
// key family in the system with no tenant scoping, because the thing
// it stores has no tenant yet. Identity material is hashed before it
// becomes key material (ADR-023:92 PII rule b): the OTP key carries
// the blind-index tag, never the email.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/csprng/core/internal/authz"
)

// Slug is the platform slug the ephemeral family is scoped under.
// Not a tenant slug: no tenant exists pre-enrollment.
const Slug = "provisional"

// Key builders. Every key carries the {slug}:otp: prefix; the
// trailing segments are hex digests or base64url tokens, so no
// separator (":", "*") can be smuggled into a key name.

// OTPKey builds the OTP-record key for a blind-index tag. The tag is
// already an HMAC digest (authz/pii.go:53-66), so it is safe key
// material by construction.
func OTPKey(tag string) string {
	return fmt.Sprintf("{%s}:otp:code:%s", Slug, tag)
}

// SessionKey builds the provisional-session key. The session ID is
// crypto-random base64url (never email-derived), so the key carries
// no identity material at all.
func SessionKey(sessionID string) string {
	return fmt.Sprintf("{%s}:otp:session:%s", Slug, sessionID)
}

// CooldownKey builds the verify-path cooldown key. It is engaged when
// a record is voided by the attempt cap, and it is what makes the
// post-void response uniform rather than a fresh-record oracle.
func CooldownKey(tag string) string {
	return fmt.Sprintf("{%s}:otp:cooldown:%s", Slug, tag)
}

// ErrStoreUnavailable is a storage failure. Callers MUST fail closed:
// a store outage on verify is indistinguishable from a wrong code
// (never "retry later" — that is itself an oracle).
var ErrStoreUnavailable = errors.New("provisional: store unavailable")

// OTPStore is the TTL'd key-value seam the service runs on.
// Production wires Valkey (cache.Client: GET/SET/DEL, TTL at write);
// tests wire MemoryStore.
//
// Value encoding is the caller's business (JSON here); the store
// treats values as opaque bytes so it never learns what it holds.
type OTPStore interface {
	// Get returns the value at key and whether it was present. A
	// missing key is not an error.
	Get(ctx context.Context, key string) ([]byte, bool, error)
	// Set writes key=value with ttl. ttl must be positive.
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	// Del deletes exactly key.
	Del(ctx context.Context, key string) error
}

// SessionRecord is the provisional session. It carries the blind-index
// tag it was minted for and its own bounds — nothing else. There is
// deliberately no search-context field: search-context preservation
// is CLIENT-SIDE (sessionStorage, the register-page pattern,
// apps/web/src/app/auth/register/page.tsx), so a reload never needs a
// server-side row to restore it. Pinned by
// TestSessionRecordCarriesNoContext.
type SessionRecord struct {
	Tag       string    `json:"tag"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// NewSessionID mints a 32-byte base64url session ID from crypto/rand
// — the journey defaultToken pattern (journey/service.go:88-101).
// NEVER email-derived: an email-derived session ID is a guessing
// target (the email is known to the attacker), and a session ID that
// correlates to the email is the cross-request correlator ADR-025 §8
// forbids. Rotated at enrollment (see Service.ConsumeSession).
func NewSessionID() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("provisional: mint session id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

// --- the test-only memory store -------------------------------------

// MemoryStore is the in-process OTPStore for hermetic tests. It is
// NOT a production store: per-process memory cannot be shared across
// replicas (see the package header). Safe for concurrent use so the
// adversarial volume tests run under -race.
type MemoryStore struct {
	mu   sync.Mutex
	now  func() time.Time
	data map[string]memEntry
}

type memEntry struct {
	value     []byte
	expiresAt time.Time
}

// NewMemoryStore returns an empty test store using time.Now.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{now: time.Now, data: make(map[string]memEntry)}
}

// SetClock pins the store's clock (tests only).
func (m *MemoryStore) SetClock(now func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

// Get implements OTPStore. An expired entry is a miss (and is swept).
func (m *MemoryStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok {
		return nil, false, nil
	}
	if !m.now().Before(e.expiresAt) {
		delete(m.data, key)
		return nil, false, nil
	}
	return append([]byte(nil), e.value...), true, nil
}

// Set implements OTPStore.
func (m *MemoryStore) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	if ttl <= 0 {
		return fmt.Errorf("provisional: set %q: ttl must be positive, got %s", key, ttl)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = memEntry{value: append([]byte(nil), value...), expiresAt: m.now().Add(ttl)}
	return nil
}

// Del implements OTPStore.
func (m *MemoryStore) Del(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

// Keys reports the live key count. Test-only, like
// s5campaign.MemorySuppressor.Bits: the zero-residue negative can only
// be proven by an occupancy check.
func (m *MemoryStore) Keys() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	n := 0
	for k, e := range m.data {
		if now.Before(e.expiresAt) {
			n++
		} else {
			delete(m.data, k)
		}
	}
	return n
}

// Raw returns the stored bytes at key without decoding. Test-only: the
// hash-at-rest assertion must read what is actually on the wire, not
// what the record struct claims.
func (m *MemoryStore) Raw(key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), e.value...), true
}

// encodeRecord marshals a record for storage.
func encodeRecord(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("provisional: encode record: %w", err)
	}
	return b, nil
}

// BlindIndexer is the seam this package needs from authz. It is the
// same interface as authz.BlindIndexer (authz/pii.go:62-66), declared
// here as a port so the domain file stays import-light; the wiring
// passes the OpenBao Transit-backed production implementation.
type BlindIndexer interface {
	BlindIndexEmailLookup(ctx context.Context, email string) (string, error)
}

// compile-time conformance: the authz interface is assignable to this
// port (same method set), so the production *openbao.BlindIndexService
// wires in without an adapter.
var _ BlindIndexer = (authz.BlindIndexer)(nil)
