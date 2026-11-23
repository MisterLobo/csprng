package booking

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/csprng/core/internal/feetypes"
)

// Money is an amount in the currency's MINOR unit (cents, pence, …)
// plus an uppercase ISO-4217 code.
//
// WHY minor units and not a decimal: ADR-007 A1 requires the payment
// event's amount to be asserted against the booking deposit, and the
// payment provider states amounts in minor units. Comparing integers
// removes the rounding question from the comparison entirely.
//
// WHY it is not the payments row yet: `payments` carries
// `amount NUMERIC(12,2)` in docs/architecture/table-schemas.md §Payments,
// but that table has no migration and no Bun model yet, so nothing may
// be read from it and nothing may be written to it. Where the durable
// expectation lives is the migration lane's call (recorded as an open
// item in TKT-188a); this type is the shape the comparison needs
// whichever representation wins.
type Money struct {
	AmountMinor int64
	Currency    string
}

// ProviderRef is the server-resolved counterparty for a booking.
//
// OrgID comes from the provider row inside the tenant schema — never
// from the request. That is what makes the booking's org_id
// server-derived (A3: org scope matches, targets never client-supplied).
type ProviderRef struct {
	ID     string
	OrgID  string
	Active bool
}

// Record is one booking row as this package sees it.
//
// Field names track the existing tenant `bookings` columns
// (migrations/000001_init.up.sql:90-105) 1:1, with Status carrying the
// CANONICAL form (see status.go) rather than the stored lowercase token.
//
// The struct deliberately carries NO PII-shaped field. Phase-0 PII is
// plaintext by design (TKT-125 Phase 0), but the Phase-0 column home is
// TBD and owned by the TKT-125 Phase-0 builder — so this slice neither
// invents a column name for it nor round-trips one. When those columns
// land they are added here and shaped out of View by the read seam.
type Record struct {
	ID         string
	Kid        string
	OrgID      string
	ProviderID string
	ConsumerID string
	SlotStart  time.Time
	SlotEnd    time.Time
	// Status is canonical (UPPER_SNAKE). The stored form crosses the
	// boundary only via StoredStatus.
	Status Status
	// IdempotencyKey is the namespaced stored key, never the raw client
	// token. Never rendered into an error, an event, or a log.
	IdempotencyKey string
	// CreatedBy is the server-derived actor (the caller's tenant-local
	// sub), never a body field.
	CreatedBy string
	CreatedAt time.Time
	// ConfirmedAt / CancelledAt map to the two timestamp columns that
	// exist on the row today.
	ConfirmedAt  *time.Time
	CancelledAt  *time.Time
	CancelReason string

	// L1 booking-leg crypto fields (TKT-051m).
	CiphertextLT                         []byte `bun:"ciphertext_lt,nullzero,type:bytea"`
	CiphertextLTNonce                    []byte `bun:"ciphertext_lt_nonce,nullzero,type:bytea"`
	DHSalt                               []byte `bun:"dh_salt,nullzero,type:bytea"`
	EphemeralConsumerPubkey              []byte `bun:"ephemeral_consumer_pubkey,nullzero,type:bytea"`
	EphemeralConsumerWrappedPrivkey      []byte `bun:"ephemeral_consumer_wrapped_privkey,nullzero,type:bytea"`
	EphemeralConsumerWrappedPrivkeyNonce []byte `bun:"ephemeral_consumer_wrapped_privkey_nonce,nullzero,type:bytea"`
	CiphertextEphemeral                  []byte `bun:"ciphertext_ephemeral,nullzero,type:bytea"`
	CiphertextEphemeralNonce             []byte `bun:"ciphertext_ephemeral_nonce,nullzero,type:bytea"`
	EnvelopeBookingID                    string `bun:"envelope_booking_id,nullzero,type:text"`
}

// Transition is a state change request against a row.
//
// It is always an EXPECTED-state change: the store moves the row only if
// it currently sits in From. A row in any other state is left untouched
// and the store reports ErrIllegalTransition. Expected-state changes are
// what make a double-apply impossible without a lock: the loser of any
// race reads a row that is no longer in From.
//
// EXPECTED-STATE IS NOT SUFFICIENT, and every implementation of this method
// MUST also apply CheckTransitionLegality. An expected-state write happily
// performs `EXPIRED → CONFIRMED` on an EXPIRED row — the expected state
// matches — so terminal stability needs its own check, inside the write,
// where a caller cannot route around it.
type Transition struct {
	From Status
	To   Status
	// At is the server clock reading stamped onto the transition
	// timestamp column that matches To (confirmed_at for CONFIRMED).
	At time.Time
	// Actor is the SERVER-DERIVED actor attribution: the authenticated
	// caller's tenant-local sub for a user-driven transition, empty for
	// the payment-port-driven one. There is no request field that can set
	// it — the service fills it from the authenticated Caller, and the
	// payment seam leaves it empty because its actor is not a tenant user.
	//
	// It is the only place `cancelledBy` lands: there is no
	// bookings.cancelled_by column and this slice invents none (parent
	// S1 (e)), so the server-derived canceller reaches the transition
	// history and the audit actor, while CancelReason carries only the
	// stable class code.
	Actor string
	// CancelReason is the SERVER-DERIVED reason class for a cancellation
	// (`To == StatusCancelled`), written to the existing
	// bookings.cancel_reason column and ignored for every other target.
	//
	// It is a code from this package's closed vocabulary (see
	// ValidCancelReason), never caller prose: a free-text reason column is
	// a PII and log-injection surface, and nothing in this package needs
	// prose to make the refund decision — the ORIGIN state does.
	CancelReason string
}

// Store is the booking persistence seam.
//
// It is an interface with a hermetic in-memory implementation because
// this slice's venue disposition is fakes only (TKT-188a Prerequisites:
// "hermetic Postgres fake … no shared cluster"): every acceptance bar in
// this ticket must run with no database armed. A durable Bun-backed
// adapter is deliberately NOT built here — see the open items in
// TKT-188a for the two column-level decisions (nullable session_id for
// PENDING rows, and the durable home of the payment-event dedup ledger)
// that the migration lane has to settle first.
//
// Every method takes kid: the tenant scope is part of every query, so a
// missing scope is a compile error rather than a forgotten filter.
type Store interface {
	// ResolveProvider returns the counterparty's tenant-local reference.
	// Implementations return ErrNotFound when the id does not exist in
	// this tenant.
	ResolveProvider(ctx context.Context, kid, providerID string) (ProviderRef, error)

	// FindByIdempotencyKey returns the row that already holds this
	// namespaced key in this tenant, if any.
	FindByIdempotencyKey(ctx context.Context, kid, idempotencyKey string) (Record, bool, error)

	// Insert persists a new row. It returns ErrDuplicateKey when the
	// idempotency key is already present, which is the store-level
	// backstop behind the dedupe read: two concurrent creates with one
	// key produce one row and one conflict.
	Insert(ctx context.Context, rec Record) error

	// Get returns a row by id within the tenant scope.
	Get(ctx context.Context, kid, bookingID string) (Record, error)

	// ListByConsumer returns one page of a consumer's bookings within
	// the tenant scope, ordered slot_start DESC, id ASC (TKT-307a).
	// cursor is opaque (encoded slot_start + id of the last row); an
	// empty cursor reads from the head. limit is the page size; the
	// returned next_cursor is empty when the page is exhausted.
	ListByConsumer(ctx context.Context, kid, consumerID string, cursor string, limit int) ([]Record, string, error)

	// ListByProvider returns one page of a provider's bookings within the
	// tenant scope, ordered slot_start DESC, id ASC (TKT-307a widening,
	// 2026-11-23). Independent callers carry the provider booking role
	// (RoleFromAuthz maps c.independent to provider) and scope by their own
	// ProviderID inside their own tenant schema. cursor is opaque; an empty
	// cursor reads from the head; next_cursor is empty when exhausted.
	// The kid-first signature keeps tenant scope a compile-time obligation.
	ListByProvider(ctx context.Context, kid, providerID string, cursor string, limit int) ([]Record, string, error)

	// Transition moves a row from t.From to t.To, stamping t.At. It
	// returns ErrIllegalTransition (with the current row) when the row
	// is not in t.From, and ErrNotFound when it is absent.
	//
	// IMPLEMENTATIONS MUST call CheckTransitionLegality(t.From, t.To)
	// BEFORE any read or write: an expected-state comparison alone permits
	// a transition out of a terminal state, and terminal stability is a
	// property of the row, not of which caller happened to ask.
	Transition(ctx context.Context, kid, bookingID string, t Transition) (Record, error)

	// ExpectedDeposit returns the amount and currency a verified
	// payment event must match before PENDING → HELD (A1). It returns
	// ErrDepositUnknown when no expectation is established yet, which
	// the caller must treat as "no transition" rather than "assume the
	// amount matches".
	ExpectedDeposit(ctx context.Context, kid, bookingID string) (Money, error)

	// SeenPaymentEvent reports whether this provider event id has already
	// been applied in this tenant (A1 dedup on event.id).
	SeenPaymentEvent(ctx context.Context, kid, eventID string) (bool, error)

	// MarkPaymentEvent records the event id as applied. It must be
	// idempotent: recording the same event twice is not an error.
	MarkPaymentEvent(ctx context.Context, kid, eventID, bookingID string) error

	// FeeConfig returns the persisted booking-fee policy for the tenant in
	// kid scope (TKT-316f columns, int64 minor units per ADR-012f). It is
	// read from server-side state in the booking's tenant scope, never from
	// a client payload. ErrFeeConfigUnavailable means no config row exists.
	FeeConfig(ctx context.Context, kid string) (feetypes.FeeConfig, error)

	// SetExpectedDeposit persists the fee-inclusive charge composed at
	// authorize time as this booking's ExpectedDeposit, so A1 and refund
	// settlement both read the amount the booker actually pays (D-F2).
	SetExpectedDeposit(ctx context.Context, kid, bookingID string, m Money) error
}

// Store errors. The service maps each to a wire code; none of them
// carries a stored value in its message.
var (
	// ErrNotFound means the row (or provider) is absent in this tenant.
	ErrNotFound = errors.New("booking: not found")
	// ErrDuplicateKey means the idempotency key already exists.
	ErrDuplicateKey = errors.New("booking: duplicate idempotency key")
	// ErrIllegalTransition means the row is not in the expected state.
	ErrIllegalTransition = errors.New("booking: illegal transition")
	// ErrDepositUnknown means no deposit expectation is established.
	ErrDepositUnknown = errors.New("booking: deposit expectation unknown")
)

// HistoryEntry is one recorded transition in the memory fake's history.
//
// The history is a TEST affordance of the fake, not a schema claim: the
// row's durable timestamps are confirmed_at / cancelled_at, and there is
// no column for "when did this row enter HELD". Asserting transitions
// through the fake's history is how this slice proves a transition
// happened; making that durable is the migration lane's open item.
type HistoryEntry struct {
	BookingID string
	From      Status
	To        Status
	At        time.Time
	// Actor is the server-derived tenant-local sub of the caller that
	// drove the transition (empty for the payment signal, whose actor is
	// the payment port, not a tenant user).
	Actor string
}

// MemoryStore is the hermetic Store implementation for this slice.
//
// Deterministic and dependency-free by construction: no clock (times are
// supplied by the caller), no database, no network. The mutex makes it
// safe under the race detector, which the concurrent-hold sibling needs
// when it starts driving two creates at one slot.
type MemoryStore struct {
	mu        sync.RWMutex
	providers map[string]ProviderRef
	byKey     map[string]string             // namespaced key -> booking id
	rows      map[string]Record             // booking id -> row
	deposits  map[string]Money              // base deposit B (PutDeposit)
	composed  map[string]Money              // fee-inclusive expectation (SetExpectedDeposit)
	fees      map[string]feetypes.FeeConfig // persisted fee config, by kid
	events    map[string]string             // event id -> booking id
	history   []HistoryEntry
	err       error
}

// compile-time pin: the fake satisfies the port.
var _ Store = (*MemoryStore)(nil)

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		providers: make(map[string]ProviderRef),
		byKey:     make(map[string]string),
		rows:      make(map[string]Record),
		deposits:  make(map[string]Money),
		composed:  make(map[string]Money),
		fees:      make(map[string]feetypes.FeeConfig),
		events:    make(map[string]string),
	}
}

// SetError makes subsequent store operations fail with err. It is the
// fail-closed seam: a store that cannot answer must refuse the request,
// never admit one.
func (s *MemoryStore) SetError(err error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
}

// PutProvider seeds or replaces a provider reference.
func (s *MemoryStore) PutProvider(p ProviderRef) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers[p.ID] = p
}

// PutDeposit seeds the expected deposit for a booking. Until the
// creation lane establishes one, this is how a test says "this booking
// expects 5000 cents of EUR".
func (s *MemoryStore) PutDeposit(bookingID string, m Money) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deposits[bookingID] = m
}

// PutFeeConfig seeds the persisted fee config for a tenant. It is the test
// fixture seam for TKT-316f's already-validated tenant row; a tenant with no
// seeded config has none, and the charge refuses fail-closed (R3).
func (s *MemoryStore) PutFeeConfig(kid string, cfg feetypes.FeeConfig) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fees == nil {
		s.fees = make(map[string]feetypes.FeeConfig)
	}
	s.fees[kid] = cfg
}

// FeeConfig implements Store. A missing config is a refusal, never a
// zero-fee default (R3).
func (s *MemoryStore) FeeConfig(_ context.Context, kid string) (feetypes.FeeConfig, error) {
	if s == nil {
		return feetypes.FeeConfig{}, ErrFeeConfigUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return feetypes.FeeConfig{}, s.err
	}
	cfg, ok := s.fees[kid]
	if !ok {
		return feetypes.FeeConfig{}, ErrFeeConfigUnavailable
	}
	return cfg, nil
}

// SetExpectedDeposit implements Store. It persists the fee-inclusive charge
// as this booking's expectation; PutDeposit's base value stays untouched so a
// retry cannot read the composed amount back as the base and double-charge.
func (s *MemoryStore) SetExpectedDeposit(_ context.Context, kid, bookingID string, m Money) error {
	if s == nil {
		return ErrChargeUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	rec, ok := s.rows[bookingID]
	if !ok || rec.Kid != kid {
		return ErrDepositUnknown
	}
	if m.AmountMinor <= 0 || m.Currency == "" {
		return ErrDepositUnknown
	}
	if s.composed == nil {
		s.composed = make(map[string]Money)
	}
	s.composed[bookingID] = m
	return nil
}

// SeedRow inserts a row directly, bypassing create. It is the fixture
// seam for tests that start from an arbitrary state (a HELD booking, a
// terminal booking) without replaying a flow.
func (s *MemoryStore) SeedRow(rec Record) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[rec.ID] = rec
	if rec.IdempotencyKey != "" {
		s.byKey[rec.IdempotencyKey] = rec.ID
	}
}

// Count returns the number of rows, for the "no duplicate row" assertion.
func (s *MemoryStore) Count() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.rows)
}

// Row returns a row by id (test accessor; no tenant scope check).
func (s *MemoryStore) Row(bookingID string) (Record, bool) {
	if s == nil {
		return Record{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.rows[bookingID]
	return rec, ok
}

// History returns the recorded transitions in order.
func (s *MemoryStore) History() []HistoryEntry {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]HistoryEntry, len(s.history))
	copy(out, s.history)
	return out
}

// LastActor returns the server-derived actor of the most recent
// transition.
func (s *MemoryStore) LastActor() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.history) == 0 {
		return ""
	}
	return s.history[len(s.history)-1].Actor
}

// SeenEventCount returns the number of dedup ledger entries.
func (s *MemoryStore) SeenEventCount() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.events)
}

// Reset clears rows, keys, ledger and history, keeping seeded providers
// and deposits. Tests that drive several assertions against one fixture
// use it so state cannot leak between cases.
func (s *MemoryStore) Reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byKey = make(map[string]string)
	s.rows = make(map[string]Record)
	s.composed = make(map[string]Money)
	s.events = make(map[string]string)
	s.history = nil
}

// ResolveProvider implements Store.
func (s *MemoryStore) ResolveProvider(_ context.Context, kid, providerID string) (ProviderRef, error) {
	if s == nil {
		return ProviderRef{}, ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return ProviderRef{}, s.err
	}
	if kid == "" {
		return ProviderRef{}, ErrNotFound
	}
	p, ok := s.providers[providerID]
	if !ok {
		return ProviderRef{}, ErrNotFound
	}
	return p, nil
}

// FindByIdempotencyKey implements Store.
func (s *MemoryStore) FindByIdempotencyKey(_ context.Context, kid, idempotencyKey string) (Record, bool, error) {
	if s == nil {
		return Record{}, false, ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Record{}, false, s.err
	}
	id, ok := s.byKey[idempotencyKey]
	if !ok {
		return Record{}, false, nil
	}
	rec, ok := s.rows[id]
	if !ok || rec.Kid != kid {
		return Record{}, false, nil
	}
	return rec, true, nil
}

// Insert implements Store.
func (s *MemoryStore) Insert(_ context.Context, rec Record) error {
	if s == nil {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if _, exists := s.rows[rec.ID]; exists {
		return ErrDuplicateKey
	}
	if rec.IdempotencyKey != "" {
		if _, taken := s.byKey[rec.IdempotencyKey]; taken {
			return ErrDuplicateKey
		}
		s.byKey[rec.IdempotencyKey] = rec.ID
	}
	s.rows[rec.ID] = rec
	return nil
}

// Get implements Store.
func (s *MemoryStore) Get(_ context.Context, kid, bookingID string) (Record, error) {
	if s == nil {
		return Record{}, ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Record{}, s.err
	}
	rec, ok := s.rows[bookingID]
	if !ok || rec.Kid != kid {
		return Record{}, ErrNotFound
	}
	return rec, nil
}

// Transition implements Store. The whole compare-and-set runs under one
// lock: read current, compare to From, write To, stamp the timestamp,
// append history. There is no window between the compare and the write.
//
// CheckTransitionLegality runs FIRST, before the lock is taken, because it
// needs no state: a terminal row must refuse an outgoing edge even when the
// expected state matches, and refusing before the read means a caller cannot
// even observe the row through a transition attempt.
func (s *MemoryStore) Transition(_ context.Context, kid, bookingID string, t Transition) (Record, error) {
	if s == nil {
		return Record{}, ErrNotFound
	}
	if err := CheckTransitionLegality(t.From, t.To); err != nil {
		return Record{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Record{}, s.err
	}
	rec, ok := s.rows[bookingID]
	if !ok || rec.Kid != kid {
		return Record{}, ErrNotFound
	}
	if rec.Status != t.From {
		return rec, fmt.Errorf("%w: booking is %s, expected %s", ErrIllegalTransition, rec.Status, t.From)
	}
	rec.Status = t.To
	switch t.To {
	case StatusConfirmed:
		at := t.At
		rec.ConfirmedAt = &at
	case StatusCancelled:
		at := t.At
		rec.CancelledAt = &at
		if t.CancelReason != "" {
			rec.CancelReason = t.CancelReason
		}
	}
	s.rows[bookingID] = rec
	s.history = append(s.history, HistoryEntry{
		BookingID: bookingID,
		From:      t.From,
		To:        t.To,
		At:        t.At,
		Actor:     t.Actor,
	})
	return rec, nil
}

// ExpectedDeposit implements Store.
func (s *MemoryStore) ExpectedDeposit(_ context.Context, kid, bookingID string) (Money, error) {
	if s == nil {
		return Money{}, ErrDepositUnknown
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Money{}, s.err
	}
	rec, ok := s.rows[bookingID]
	if !ok || rec.Kid != kid {
		return Money{}, ErrDepositUnknown
	}
	// A fee-inclusive expectation composed at authorize time takes precedence
	// over the base deposit: A1 and refund settlement must read the amount the
	// booker actually pays (D-F1/D-F2).
	if m, composed := s.composed[bookingID]; composed {
		return m, nil
	}
	m, ok := s.deposits[bookingID]
	if !ok {
		return Money{}, ErrDepositUnknown
	}
	return m, nil
}

// SeenPaymentEvent implements Store.
func (s *MemoryStore) SeenPaymentEvent(_ context.Context, kid, eventID string) (bool, error) {
	if s == nil {
		return false, ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return false, s.err
	}
	if kid == "" || eventID == "" {
		return false, ErrNotFound
	}
	_, ok := s.events[kid+"|"+eventID]
	return ok, nil
}

// MarkPaymentEvent implements Store. Recording the same event twice is
// not an error — the ledger is a set, not a counter.
func (s *MemoryStore) MarkPaymentEvent(_ context.Context, kid, eventID, bookingID string) error {
	if s == nil {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.events[kid+"|"+eventID] = bookingID
	return nil
}

// Statuses returns the canonical vocabulary, sorted for stable output.
// It exists so a test or an operator surface can enumerate the state
// machine without reaching into unexported state.
func Statuses() []Status {
	out := statusVocabulary()
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
