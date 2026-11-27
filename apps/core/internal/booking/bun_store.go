package booking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/feetypes"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/uptrace/bun"
)

// BunStore is the durable booking Store (TKT-188b).
//
// IT EXISTS BECAUSE TWO MIGRATIONS LANDED FIRST. TKT-188a shipped only the
// hermetic MemoryStore and named its blockers: `bookings.session_id` was
// NOT NULL, which no PENDING row can satisfy (a session does not exist until
// the booking is confirmed), and the A1 dedup ledger had no column home at
// all. Migration 000028 makes session_id nullable and 000029 adds
// tenant.payment_events keyed by event_id. With those in place a PENDING row
// is writable and dedup survives a restart, so the endpoint lane's seams can
// be filled for real.
//
// # Tenant scope
//
// The schema IS the tenant boundary (rbac-rls.md §3.3): no tenant_id column,
// no cross-schema foreign keys. Every call therefore runs inside a
// transaction that (a) pins a statement timeout and (b) sets the tenant
// schema as the search_path, both SET LOCAL so they revert with the
// The kid comes from the caller as a PARAMETER. It is first shape-validated
// by ValidateTenantScope (the injection guard for any identifier entering a
// SET LOCAL statement), then mapped to a schema name through the injected
// SchemaResolver — NOT derived from the kid itself. Deriving `tenant_` + kid
// is a latent bug (TKT-299): in production the kid is a UUID tenant id from the
// auth claims, not the slug-shaped value the schema is named from, so the
// derived schema does not exist and every query answers 42P01. The resolver
// returns the tenant ROW's own schema name.
//
// This mirrors internal/availability's BunStore.withTenant, which is the same
// requirement solved the same way in this repository.
//
// # The status mapping happens HERE, at the boundary
//
// ADR-007 A5 wants the UPPER_SNAKE vocabulary in one place and the stored
// values in another. This adapter is the boundary: writes go through
// StoredStatus (canonical -> lowercase), reads go through CanonicalStatus,
// and no SQL statement in this file contains a status literal. A test pins
// both directions for all eight states.
//
// # What is NOT here
//
//   - The deposit expectation. `payments` has no migration and no Bun
//     model, so there is no column to read an amount from and this slice may
//     not invent one (parent S1 (e)). ExpectedDeposit therefore returns
//     ErrDepositUnknown unless a DepositResolver is injected — which means a
//     durable deployment REFUSES PENDING -> HELD on the amount assertion
//     (A1) rather than skipping it. That refusal is the honest state until
//     the migration lane lands the payments table; it is not a silent pass.
//   - Audit emission (TKT-143 emitter / TKT-150 sink) and money movement
//     (the payment-port owner lane). Both are injected as ports by the saga.
type BunStore struct {
	// db is a tenant-agnostic handle: the tenant schema is set per
	// transaction from the kid argument, so one handle serves every tenant.
	// A handle from models.NewTenantDB (startup search_path) also works.
	db *bun.DB
	// deposits resolves the A1 deposit expectation. Optional; nil means
	// ErrDepositUnknown for every booking (see the type comment).
	deposits DepositResolver
	// feeConfig reads the persisted tenant fee config in kid scope. Optional;
	// nil fails closed with ErrFeeConfigUnavailable — the tenant/journey lane
	// owns the public.tenants reader and injects it here (R1/R3).
	feeConfig func(context.Context, string) (feetypes.FeeConfig, error)
	// writeDeposit persists a composed fee-inclusive expectation. Optional;
	// nil fails closed, matching ExpectedDeposit while payments has no
	// migration (no column is invented by this ticket).
	writeDeposit func(context.Context, string, string, Money) error
	// statementTimeout bounds a single statement per transaction.
	statementTimeout string
	// schemaResolver maps a tenant kid to the authoritative schema name.
	// Injected via WithSchemaResolver; nil fails closed as ErrSagaUnavailable.
	schemaResolver SchemaResolver
}

// SchemaResolver maps a tenant kid to the tenant ROW's own schema name.
//
// The store does NOT derive the schema from the kid — `tenant_` + kid is a
// latent bug (TKT-299): in production the kid is a UUID tenant id from the
// auth claims, not the slug-shaped value the schema is named from, so the
// derived schema does not exist and the query answers 42P01. The resolver
// returns the schema name resolved through the tenant directory.
//
// A nil schema string returned without error is treated as ErrInvalidTenantScope
// (the kid cannot address a schema: a caller-data bug, not an infra failure).
// A resolver error is folded as ErrSagaUnavailable (directory health is an
// infra fact).
type SchemaResolver func(ctx context.Context, kid string) (string, error)

// DepositResolver supplies the expected deposit for A1's amount assertion.
//
// It is a port rather than a column read because the column does not exist
// yet (`payments` has no migration). The payment-port owner lane implements
// it once that table lands; until then the durable store refuses the amount
// assertion instead of assuming it.
type DepositResolver interface {
	// ExpectedDeposit returns the amount and currency a verified payment
	// event must match for bookingID in this tenant, or
	// ErrDepositUnknown when no expectation is established.
	ExpectedDeposit(ctx context.Context, kid, bookingID string) (Money, error)
}

// NewBunStore constructs the durable store over a handle. A nil db is
// retained and every method fails closed rather than panicking in a request.
func NewBunStore(db *bun.DB, opts ...BunStoreOption) *BunStore {
	s := &BunStore{db: db, statementTimeout: "2s"}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// BunStoreOption configures a BunStore.
type BunStoreOption func(*BunStore)

// WithDepositResolver injects the A1 deposit expectation source.
func WithDepositResolver(r DepositResolver) BunStoreOption {
	return func(s *BunStore) { s.deposits = r }
}

// WithFeeConfigResolver injects the persisted tenant fee-config reader (the
// public.tenants fee_* columns owned by TKT-316f). Without it, fee reads fail
// closed rather than defaulting to a zero fee (R3).
func WithFeeConfigResolver(fn func(context.Context, string) (feetypes.FeeConfig, error)) BunStoreOption {
	return func(s *BunStore) { s.feeConfig = fn }
}

// WithDepositWriter injects the persistence seam for a composed fee-inclusive
// expectation. Without it the durable charge path refuses at SetExpectedDeposit
// rather than inventing a payments column (schema-free by TKT-188f).
func WithDepositWriter(fn func(context.Context, string, string, Money) error) BunStoreOption {
	return func(s *BunStore) { s.writeDeposit = fn }
}

// FeeConfig implements Store through the injected tenant-row reader. It fails
// closed when no reader is wired: a missing config is a refusal, not a zero
// fee (R3).
func (s *BunStore) FeeConfig(ctx context.Context, kid string) (feetypes.FeeConfig, error) {
	if s == nil || s.feeConfig == nil {
		return feetypes.FeeConfig{}, ErrFeeConfigUnavailable
	}
	return s.feeConfig(ctx, kid)
}

// SetExpectedDeposit implements Store through the injected writer. It fails
// closed when no writer is wired (payments has no migration yet).
func (s *BunStore) SetExpectedDeposit(ctx context.Context, kid, bookingID string, m Money) error {
	if s == nil || s.writeDeposit == nil {
		return ErrChargeUnavailable
	}
	return s.writeDeposit(ctx, kid, bookingID, m)
}

// WithStatementTimeout overrides the per-statement ceiling inside a tenant
// transaction. A non-positive or unparsable value is ignored rather than
// disabling the bound.
func WithStatementTimeout(d time.Duration) BunStoreOption {
	return func(s *BunStore) {
		if d <= 0 {
			return
		}
		s.statementTimeout = d.String()
	}
}

// WithSchemaResolver injects the tenant-scope resolver the store uses
// instead of deriving a schema name from the kid. A nil resolver left
// in place fails closed as ErrSagaUnavailable on every tenant call.
func WithSchemaResolver(r SchemaResolver) BunStoreOption {
	return func(s *BunStore) { s.schemaResolver = r }
}

// compile-time pins: the durable adapter satisfies the saga port, which
// includes the endpoint port.
var (
	_ SagaStore = (*BunStore)(nil)
	_ Store     = (*BunStore)(nil)
)

// Entity keys are UUID columns end to end (TKT-148's convergence, executed
// by TKT-154), so every provider/consumer/booking predicate carries a parsed
// uuid.UUID and compares UUID to UUID with no ::text cast — a cast on either
// side makes the primary and provider-leading indexes unusable and degrades
// the statement to a sequential scan (the exact regression
// internal/availability pinned a test for).
const (
	providerLockQuery = `
SELECT id FROM providers WHERE id = ? FOR UPDATE`

	providerQuery = `
SELECT p.id, p.org_id, p.status
FROM providers AS p
WHERE p.id = ?
LIMIT 1`

	bookingByKeyQuery = `
	SELECT id, org_id, provider_id, consumer_id, status, slot_start, slot_end,
	       idempotency_key, created_by, created_at, confirmed_at, cancelled_at, cancel_reason,
	       ciphertext_lt, ciphertext_lt_nonce, dh_salt, ephemeral_consumer_pubkey,
	       ephemeral_consumer_wrapped_privkey, ephemeral_consumer_wrapped_privkey_nonce,
	       ciphertext_ephemeral, ciphertext_ephemeral_nonce, envelope_booking_id
	FROM bookings
	WHERE idempotency_key = ?
	LIMIT 1`

	bookingByIDQuery = `
	SELECT id, org_id, provider_id, consumer_id, status, slot_start, slot_end,
	       idempotency_key, created_by, created_at, confirmed_at, cancelled_at, cancel_reason,
	       ciphertext_lt, ciphertext_lt_nonce, dh_salt, ephemeral_consumer_pubkey,
	       ephemeral_consumer_wrapped_privkey, ephemeral_consumer_wrapped_privkey_nonce,
	       ciphertext_ephemeral, ciphertext_ephemeral_nonce, envelope_booking_id
	FROM bookings
	WHERE id = ?
	LIMIT 1`

	// slotConflictQuery is the derived soft-lock read: a row in a
	// slot-occupying state overlapping the CANDIDATE window, half-open.
	//
	// THE ARGUMENT ORDER IS (candidate end, candidate start), because the
	// predicates read `slot_start < candidateEnd` and `slotEnd <
	// candidateStart`. It is the single easiest thing in this file to get
	// backwards, and getting it backwards does not error — it silently
	// matches nothing, which turns the single-winner election into
	// "everyone wins". It is therefore built in ONE helper
	// (slotConflictArgs) rather than assembled at two call sites, and the
	// venue-backed election test is what proves the order.
	//
	// `IN (?)` is filled with bun.In(occupyingStoredStatuses()) rather than
	// a bare Go slice, and that is load-bearing rather than stylistic: Bun
	// v1.2.18 formats a raw []string argument as a QUOTED JSON literal
	// ('["pending","held"]'), which Postgres does not accept in an IN list.
	// bun.In expands to `IN ('pending', 'held')`. The test suite renders
	// this statement and asserts the expansion, because a wrong rendering
	// here would only surface as a runtime error against a live database.
	//
	// No status literal appears in the SQL text: the vocabulary travels as a
	// bound value built from Status.OccupiesSlot, so status.go stays its
	// only home.
	slotConflictQuery = `
SELECT id FROM bookings
WHERE provider_id = ?
  AND status IN (?)
  AND slot_start < ?
  AND slot_end > ?
ORDER BY slot_start, created_at, id
LIMIT 1`

	// updateStatusQuery is the expected-state transition as a single
	// conditional UPDATE. `WHERE status = ?` is what makes a double-apply
	// impossible without a lock: the loser of any race matches zero rows.
	// Timestamp columns follow the target state (confirmed_at for
	// CONFIRMED, cancelled_at for CANCELLED), matching the MemoryStore and
	// the existing columns.
	//
	// `cancel_reason` is written the same guarded way: the existing column
	// carries a server-derived reason CLASS (never caller prose), and it is
	// only touched for a cancellation. The two boolean arms keep the
	// statement's placeholder count stable and keep every other target
	// state from clearing the column.
	updateStatusQuery = `
UPDATE bookings
SET status = ?,
    confirmed_at = CASE WHEN ? THEN ? ELSE confirmed_at END,
    cancelled_at = CASE WHEN ? THEN ? ELSE cancelled_at END,
    cancel_reason = CASE WHEN ? THEN ? ELSE cancel_reason END
WHERE id = ? AND status = ?
RETURNING id, status`

	insertBookingQuery = `
INSERT INTO bookings (
    id, org_id, provider_id, consumer_id, session_id, status,
    idempotency_key, slot_start, slot_end, created_by, created_at,
    ciphertext_lt, ciphertext_lt_nonce, dh_salt, ephemeral_consumer_pubkey,
    ephemeral_consumer_wrapped_privkey, ephemeral_consumer_wrapped_privkey_nonce,
    ciphertext_ephemeral, ciphertext_ephemeral_nonce, envelope_booking_id
) VALUES (?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id`

	paymentEventSeenQuery = `
SELECT booking_id FROM payment_events WHERE event_id = ? LIMIT 1`

	markPaymentEventQuery = `
INSERT INTO payment_events (event_id, event_type, booking_id, received_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (event_id) DO NOTHING
RETURNING event_id`
)

// bunBookingRow is one booking row. Entity keys are uuid.UUID natively; the
// nullable columns are sql.Null* because a PENDING row has no key, no
// confirmation, and no cancellation, which is exactly the shape migration
// 000028 unblocked.
type bunBookingRow struct {
	ID             uuid.UUID
	OrgID          string
	ProviderID     uuid.UUID
	ConsumerID     uuid.UUID
	Status         string
	SlotStart      time.Time
	SlotEnd        time.Time
	IdempotencyKey sql.NullString
	CreatedBy      string
	CreatedAt      time.Time
	ConfirmedAt    sql.NullTime
	CancelledAt    sql.NullTime
	CancelReason   sql.NullString

	// L1 crypto fields
	CiphertextLT                         []byte
	CiphertextLTNonce                    []byte
	DHSalt                               []byte
	EphemeralConsumerPubkey              []byte
	EphemeralConsumerWrappedPrivkey      []byte
	EphemeralConsumerWrappedPrivkeyNonce []byte
	CiphertextEphemeral                  []byte
	CiphertextEphemeralNonce             []byte
	EnvelopeBookingID                    sql.NullString
}

// recordFromRow maps a row onto the domain Record, crossing the status
// boundary through CanonicalStatus. A stored value this package cannot name
// is an error rather than a guess: a booking whose state is unknown must not
// be driven by this adapter.
func (b *bunBookingRow) record() (Record, error) {
	status, err := CanonicalStatus(b.Status)
	if err != nil {
		return Record{}, err
	}
	rec := Record{
		ID:             b.ID.String(),
		OrgID:          b.OrgID,
		ProviderID:     b.ProviderID.String(),
		ConsumerID:     b.ConsumerID.String(),
		Status:         status,
		SlotStart:      b.SlotStart.UTC(),
		SlotEnd:        b.SlotEnd.UTC(),
		IdempotencyKey: b.IdempotencyKey.String,
		CreatedBy:      b.CreatedBy,
		CreatedAt:      b.CreatedAt.UTC(),
	}
	if b.ConfirmedAt.Valid {
		at := b.ConfirmedAt.Time.UTC()
		rec.ConfirmedAt = &at
	}
	if b.CancelledAt.Valid {
		at := b.CancelledAt.Time.UTC()
		rec.CancelledAt = &at
	}
	rec.CancelReason = b.CancelReason.String
	rec.CiphertextLT = b.CiphertextLT
	rec.CiphertextLTNonce = b.CiphertextLTNonce
	rec.DHSalt = b.DHSalt
	rec.EphemeralConsumerPubkey = b.EphemeralConsumerPubkey
	rec.EphemeralConsumerWrappedPrivkey = b.EphemeralConsumerWrappedPrivkey
	rec.EphemeralConsumerWrappedPrivkeyNonce = b.EphemeralConsumerWrappedPrivkeyNonce
	rec.CiphertextEphemeral = b.CiphertextEphemeral
	rec.CiphertextEphemeralNonce = b.CiphertextEphemeralNonce
	rec.EnvelopeBookingID = b.EnvelopeBookingID.String
	return rec, nil
}

// withTenant runs fn inside a transaction scoped to the tenant schema.
//
// READ COMMITTED is deliberate for reads (one snapshot per statement is all a
// single-row read needs) and the write paths take their own row locks, so a
// stronger isolation level would buy nothing here and would cost retry
// failures on the hot provider row.
func (s *BunStore) withTenant(ctx context.Context, kid string, fn func(context.Context, bun.Tx) error) error {
	if s == nil || s.db == nil {
		return ErrSagaUnavailable
	}
	if err := ValidateTenantScope(kid); err != nil {
		// An unusable scope is a caller bug, not an infrastructure failure,
		// and it must NOT be laundered into a 503 by mapStoreError. It gets
		// its own sentinel precisely so that distinction survives the fold.
		return fmt.Errorf("%w: %v", ErrInvalidTenantScope, err)
	}
	if s.schemaResolver == nil {
		// No resolver injected: fail closed rather than deriving a schema
		// from the kid (which would address tenant_<kid>, a non-existent
		// schema for a UUID kid — TKT-299).
		return ErrSagaUnavailable
	}
	schema, err := s.schemaResolver(ctx, kid)
	if err != nil {
		// A resolver error is an infrastructure fact (the tenant directory
		// could not answer), not a caller-data bug: fold as ErrSagaUnavailable.
		return fmt.Errorf("%w: %v", ErrSagaUnavailable, err)
	}
	if schema == "" {
		// The directory answered but carried no schema name for this kid.
		// That is a caller-data problem (the kid cannot address a schema),
		// so it is ErrInvalidTenantScope, distinct from ErrSagaUnavailable.
		return fmt.Errorf("%w: resolved tenant scope carries no schema name", ErrInvalidTenantScope)
	}
	quoted := `"` + strings.ReplaceAll(schema, `"`, `""`) + `"`
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if s.statementTimeout != "" {
			if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '"+s.statementTimeout+"'"); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "SET LOCAL search_path TO "+quoted); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

// ErrInvalidTenantScope means the tenant scope cannot address a schema: it
// is a caller bug (a bad kid), never an infrastructure failure, and it is
// deliberately distinct from ErrSagaUnavailable so the two are not both
// reported as 503.
var ErrInvalidTenantScope = errors.New("booking: tenant scope is not addressable")

// mapStoreError folds a driver failure into this package's sentinels.
//
// TWO DRIVER CODES ARE NAMED, and they are different facts, not two spellings
// of one: `23505` (unique_violation) is bookings.idempotency_key — the DEDUPE
// key, whose remedy is to re-read by key and return the original row — and
// `23P01` (exclusion_violation) is bookings_slot_no_overlap — the SLOT, whose
// remedy is to tell the caller the window is gone (ADR-007
// `Amendment 2026-10-04` §M4). Conflating them would make a slot loss
// indistinguishable from an idempotent replay.
//
// Anything unrecognised becomes ErrSagaUnavailable so the endpoint layer
// answers 503 (fail closed) rather than surfacing a driver string — and so a
// driver message can never reach a caller with a stored value in it.
func mapStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrDuplicateKey) ||
		errors.Is(err, ErrIllegalTransition) || errors.Is(err, ErrDepositUnknown) ||
		errors.Is(err, ErrSagaUnavailable) || errors.Is(err, ErrInvalidTenantScope) ||
		errors.Is(err, ErrTargetProviderUnavailable) || errors.Is(err, ErrRefundPortUnavailable) ||
		errors.Is(err, ErrRefundAmountMismatch) || errors.Is(err, ErrSlotUnavailable) ||
		errors.Is(err, ErrIdempotencyKeyOwnedByOtherCaller) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23P01": // exclusion_violation
			// bookings_slot_no_overlap (ADR-007 `Amendment 2026-10-04`
			// §M4, migration 000030) refuses a second row claiming an
			// overlapping window for the same provider while the first is
			// in a slot-occupying state. It is NOT a key conflict: it fires
			// on a DISJOINT idempotency key too, and there is no key to
			// re-read — so ErrDuplicateKey's documented remedy ("re-read by
			// key and return the original row") is precisely the wrong
			// behaviour for a lost slot, and mapping it there would report a
			// slot loss as an idempotent replay.
			//
			// ErrSlotUnavailable is the existing sentinel for exactly this
			// fact, it is already in the pass-through list above, and it is
			// what the in-transaction overlap re-check already returns, so
			// the two ways a reservation can lose the slot converge on ONE
			// caller-visible outcome (ADR-007 §M7's layering: the lock
			// elects and attributes, the constraint refuses the write).
			return ErrSlotUnavailable
		case "23505": // unique_violation
			// bookings.idempotency_key is UNIQUE, so this is the dedupe
			// backstop firing. The caller re-reads by key and returns the
			// original row, exactly as the memory path does.
			return ErrDuplicateKey
		default:
			// The SQLSTATE travels; the MESSAGE does not. A Postgres
			// message can quote the offending row ("duplicate key value ...
			// booking:create:{kid}:{token}"), and this package's
			// never-echo rule for keys reaches an error string just as
			// firmly as it reaches a log line. The detail belongs in the
			// caller's log, keyed by this SQLSTATE.
			return fmt.Errorf("%w: database error %s", ErrSagaUnavailable, pgErr.Code)
		}
	}
	return ErrSagaUnavailable
}

// ResolveProvider implements Store. A provider's status decides whether it is
// bookable: the model carries `active|inactive|suspended`, and the domain
// asks for Active.
func (s *BunStore) ResolveProvider(ctx context.Context, kid, providerID string) (ProviderRef, error) {
	key, err := parseEntityKey(providerID)
	if err != nil {
		return ProviderRef{}, ErrNotFound
	}
	var ref ProviderRef
	err = s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		var row struct {
			ID     uuid.UUID
			OrgID  sql.NullString
			Status string
		}
		if err := tx.NewRaw(providerQuery, key).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		ref = ProviderRef{ID: row.ID.String(), OrgID: row.OrgID.String, Active: row.Status == providerStatusActive}
		return nil
	})
	if err != nil {
		return ProviderRef{}, mapStoreError(err)
	}
	return ref, nil
}

// providerStatusActive is the one provider-status literal this file needs:
// it is not part of the booking state vocabulary that status.go owns, and it
// is pinned by the DDL. Named so the comparison is greppable.
const providerStatusActive = "active"

// FindByIdempotencyKey implements Store.
func (s *BunStore) FindByIdempotencyKey(ctx context.Context, kid, idempotencyKey string) (Record, bool, error) {
	if idempotencyKey == "" {
		return Record{}, false, nil
	}
	var rec Record
	var found bool
	err := s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		row, ok, err := loadBookingByKey(ctx, tx, idempotencyKey)
		if err != nil || !ok {
			return err
		}
		mapped, err := row.record()
		if err != nil {
			return err
		}
		rec, found = mapped, true
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Record{}, false, nil
		}
		return Record{}, false, mapStoreError(err)
	}
	if found {
		rec.Kid = kid
	}
	return rec, found, nil
}

// Get implements Store.
func (s *BunStore) Get(ctx context.Context, kid, bookingID string) (Record, error) {
	key, err := parseEntityKey(bookingID)
	if err != nil {
		return Record{}, ErrNotFound
	}
	var rec Record
	err = s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		var row bunBookingRow
		if err := tx.NewRaw(bookingByIDQuery, key).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		mapped, err := row.record()
		if err != nil {
			return err
		}
		rec = mapped
		return nil
	})
	if err != nil {
		return Record{}, mapStoreError(err)
	}
	rec.Kid = kid
	return rec, nil
}

// Insert implements Store.
//
// THIS IS A BARE INSERT: no provider-row lock, no slot election, no re-check.
// That is not an oversight and it is no longer a double-booking risk — the
// table's own `bookings_slot_no_overlap` exclusion constraint (ADR-007
// `Amendment 2026-10-04` §M4, migration 000030) refuses a second row claiming
// an overlapping window for the same provider in a slot-occupying state,
// whichever code path wrote it and whatever the isolation level is. This
// method is the TKT-188d static-gate finding 1 shape: the DB is now the
// enforcement point, not the missing election.
//
// What this method OWNS is the caller-visible meaning of that refusal.
// `mapStoreError` folds SQLSTATE `23P01` to ErrSlotUnavailable, so a caller
// that lost the slot is told so and is never handed a raw driver error (which
// `mapStoreError`'s fail-closed rule would otherwise report as 503
// BOOKING_STORE_UNAVAILABLE — telling a client the store is down when the
// store is working exactly as designed). The endpoint's other refusal, the
// UNIQUE idempotency key, keeps its own code and its own remedy.
func (s *BunStore) Insert(ctx context.Context, rec Record) error {
	key, err := recordKeys(rec)
	if err != nil {
		return err
	}
	stored, err := StoredStatus(rec.Status)
	if err != nil {
		return err
	}
	err = s.withTenant(ctx, rec.Kid, func(ctx context.Context, tx bun.Tx) error {
		return insertBooking(ctx, tx, key, stored, rec)
	})
	return mapStoreError(err)
}

// bookingKeys is the parsed entity-key set of one row.
type bookingKeys struct {
	id         uuid.UUID
	providerID uuid.UUID
	consumerID uuid.UUID
}

// recordKeys validates and parses a Record's identity fields. A malformed
// key is a caller bug and is reported as ErrNotFound (nothing about a
// half-valid key should reach a driver).
func recordKeys(rec Record) (bookingKeys, error) {
	id, err := parseEntityKey(rec.ID)
	if err != nil {
		return bookingKeys{}, ErrNotFound
	}
	providerID, err := parseEntityKey(rec.ProviderID)
	if err != nil {
		return bookingKeys{}, ErrNotFound
	}
	consumerID, err := parseEntityKey(rec.ConsumerID)
	if err != nil {
		return bookingKeys{}, ErrNotFound
	}
	return bookingKeys{id: id, providerID: providerID, consumerID: consumerID}, nil
}

// insertBooking writes one PENDING-shaped row. session_id is written as NULL
// explicitly, because that is the whole point of migration 000028: the
// pre-session states have no session row.
func insertBooking(ctx context.Context, tx bun.Tx, keys bookingKeys, storedStatus string, rec Record) error {
	// The RETURNING id is read into a string rather than a throwaway
	// struct{}: Bun maps result columns onto struct FIELDS, so a struct
	// with no matching field is a scan error, not an ignore.
	var returnedID string
	return tx.NewRaw(
		insertBookingQuery,
		keys.id, rec.OrgID, keys.providerID, keys.consumerID, storedStatus,
		nullableText(rec.IdempotencyKey), rec.SlotStart.UTC(), rec.SlotEnd.UTC(),
		rec.CreatedBy, rec.CreatedAt.UTC(),
		rec.CiphertextLT, rec.CiphertextLTNonce, rec.DHSalt, rec.EphemeralConsumerPubkey,
		rec.EphemeralConsumerWrappedPrivkey, rec.EphemeralConsumerWrappedPrivkeyNonce,
		rec.CiphertextEphemeral, rec.CiphertextEphemeralNonce, nullableText(rec.EnvelopeBookingID),
	).Scan(ctx, &returnedID)
}

// nullableText maps an empty string to SQL NULL, so two rows created without
// an idempotency key do not collide on the UNIQUE column (NULLs are distinct
// in a unique index — the same reason 000028 used a plain UNIQUE).
func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// Transition implements Store as one conditional UPDATE.
//
// Zero rows updated means the row was not in t.From — the expected-state
// refusal — OR the row is absent. Those are distinguished by re-reading, so
// the caller gets ErrIllegalTransition (with the current row) versus
// ErrNotFound, exactly as the port documents.
//
// CheckTransitionLegality runs BEFORE the transaction, which is the point:
// an expected-state UPDATE would happily move a terminal row (its WHERE
// clause matches), so the terminal refusal has to be a separate check that
// no caller can skip by reaching this method directly.
func (s *BunStore) Transition(ctx context.Context, kid, bookingID string, t Transition) (Record, error) {
	if err := CheckTransitionLegality(t.From, t.To); err != nil {
		return Record{}, mapStoreError(err)
	}
	key, err := parseEntityKey(bookingID)
	if err != nil {
		return Record{}, ErrNotFound
	}
	fromStored, err := StoredStatus(t.From)
	if err != nil {
		return Record{}, err
	}
	toStored, err := StoredStatus(t.To)
	if err != nil {
		return Record{}, err
	}
	var (
		updated bool
		current Record
	)
	err = s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		stampsConfirmed := t.To == StatusConfirmed
		stampsCancelled := t.To == StatusCancelled
		var got struct {
			ID     uuid.UUID
			Status string
		}
		scanErr := tx.NewRaw(
			updateStatusQuery,
			toStored, stampsConfirmed, t.At.UTC(), stampsCancelled, t.At.UTC(),
			stampsCancelled, nullableText(t.CancelReason),
			key, fromStored,
		).Scan(ctx, &got)
		if scanErr == nil {
			updated = true
			// TKT-207aa / ADR-052 D2 step 1: the outbox row belongs to THIS
			// transaction, after the expected-state write succeeds. A
			// rollback of the transition rolls the row back with it, so no
			// event can fire for an unconfirmed booking. Re-read the row
			// through the same tx: the slot fields in the payload are the
			// authoritative ones, never caller-supplied. withTenant has
			// already validated kid and resolved the schema server-side;
			// "" is passed as the caller tenant deliberately — there is no
			// request field that could carry one, and upsertConfirmedOutbox
			// refuses any non-empty value.
			if eventType := confirmedOutboxEventType(t); eventType != "" {
				var authoritative bunBookingRow
				if err := tx.NewRaw(bookingByIDQuery, key).Scan(ctx, &authoritative); err != nil {
					return err
				}
				carrier, err := authoritative.record()
				if err != nil {
					return err
				}
				// TKT-207ac: this transition is the PRODUCTION caller of the
				// shared carrier seam. On confirm the upsert re-emits
				// BookingConfirmed with the slot re-read from the authoritative
				// row inside this transaction; latest-event-wins replaces any
				// stale payload on the single booking_id row. There is no slot
				// UPDATE here -- reschedule is this re-emission. EmitReconciliationCarrier
				// supplies no caller tenant by construction, so no request
				// value can reach the routing key.
				if err := EmitReconciliationCarrier(ctx, tx, kid, carrier, eventType, t.At); err != nil {
					return err
				}
			}
			return nil
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}
		// Zero rows: absent, or not in the expected state. Re-read to tell
		// them apart, and map the status through the boundary so the
		// returned row is canonical.
		var row bunBookingRow
		if err := tx.NewRaw(bookingByIDQuery, key).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		mapped, err := row.record()
		if err != nil {
			return err
		}
		current = mapped
		return fmt.Errorf("%w: booking is %s, expected %s", ErrIllegalTransition, mapped.Status, t.From)
	})
	if err != nil {
		if errors.Is(err, ErrIllegalTransition) {
			current.Kid = kid
			return current, err
		}
		return Record{}, mapStoreError(err)
	}
	_ = updated
	// Re-read once so the caller gets the full row (timestamps included)
	// rather than a two-field projection.
	return s.Get(ctx, kid, bookingID)
}

// ExpectedDeposit implements Store through the injected resolver.
//
// WITHOUT a resolver this returns ErrDepositUnknown, which the domain layer
// treats as a refusal (422 + alert) — never as "assume the amount matches".
// That is the correct behaviour while `payments` has no migration: A1's
// amount assertion must not be skipped, and this adapter will not invent a
// column to satisfy it.
func (s *BunStore) ExpectedDeposit(ctx context.Context, kid, bookingID string) (Money, error) {
	if s == nil || s.deposits == nil {
		return Money{}, ErrDepositUnknown
	}
	m, err := s.deposits.ExpectedDeposit(ctx, kid, bookingID)
	if err != nil {
		return Money{}, err
	}
	return m, nil
}

// SeenPaymentEvent implements Store against tenant.payment_events, whose
// PRIMARY KEY on event_id is what makes dedup race-free (migration 000029).
func (s *BunStore) SeenPaymentEvent(ctx context.Context, kid, eventID string) (bool, error) {
	if eventID == "" {
		return false, ErrNotFound
	}
	seen := false
	err := s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		var row struct {
			BookingID uuid.UUID
		}
		if err := tx.NewRaw(paymentEventSeenQuery, eventID).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		seen = true
		return nil
	})
	if err != nil {
		return false, mapStoreError(err)
	}
	return seen, nil
}

// MarkPaymentEvent implements Store as an INSERT ... ON CONFLICT DO NOTHING,
// which is idempotent by construction: recording the same event twice is not
// an error, and two concurrent deliveries cannot both insert.
func (s *BunStore) MarkPaymentEvent(ctx context.Context, kid, eventID, bookingID string) error {
	key, err := parseEntityKey(bookingID)
	if err != nil {
		return ErrNotFound
	}
	err = s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		var got struct {
			EventID string
		}
		if err := tx.NewRaw(markPaymentEventQuery, eventID, EventPaymentIntentSucceeded, key, time.Now().UTC()).Scan(ctx, &got); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				// ON CONFLICT DO NOTHING with RETURNING yields no row: the
				// event is already recorded, which is the idempotent
				// success the port documents.
				return nil
			}
			return err
		}
		return nil
	})
	return mapStoreError(err)
}

// FindSlotConflict implements SagaStore: the derived soft-lock read.
//
// `status = ANY(?)` carries the slot-occupying vocabulary as a parameter
// built from Status.OccupiesSlot(), so this file never hardcodes a state and
// the derivation stays the single source of truth in status.go.
func (s *BunStore) FindSlotConflict(ctx context.Context, kid, providerID string, start, end time.Time) (string, bool, error) {
	key, err := parseEntityKey(providerID)
	if err != nil {
		return "", false, nil
	}
	if !end.After(start) {
		return "", false, nil
	}
	occupying, err := occupyingStoredStatuses()
	if err != nil {
		return "", false, err
	}
	var holder string
	err = s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		var row struct {
			ID uuid.UUID
		}
		if err := tx.NewRaw(slotConflictQuery, slotConflictArgs(key, occupying, start, end)...).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		holder = row.ID.String()
		return nil
	})
	if err != nil {
		return "", false, mapStoreError(err)
	}
	if holder == "" {
		return "", false, nil
	}
	return holder, true, nil
}

// slotConflictArgs builds slotConflictQuery's argument list in the order the
// statement expects. See the constant's comment for why this is a helper.
func slotConflictArgs(providerID uuid.UUID, occupying []string, start, end time.Time) []any {
	return []any{
		providerID,
		bun.List(occupying),
		// slot_start < ?  -> the CANDIDATE's end
		end.UTC(),
		// slot_end > ?    -> the CANDIDATE's start
		start.UTC(),
	}
}

// occupyingStoredStatuses renders the slot-occupying states for the `= ANY(?)`
// predicate, derived from Status.OccupiesSlot so the derivation has exactly
// one source.
func occupyingStoredStatuses() ([]string, error) {
	var out []string
	for _, s := range statusVocabulary() {
		if !s.OccupiesSlot() {
			continue
		}
		stored, err := StoredStatus(s)
		if err != nil {
			return nil, err
		}
		out = append(out, stored)
	}
	if len(out) == 0 {
		return nil, errors.New("booking: no slot-occupying status in the vocabulary")
	}
	return out, nil
}

// ReservePending implements SagaStore: the atomic PENDING write plus the
// single-winner slot election.
//
// # The election is a ROW LOCK ON THE PROVIDER, and the constraint is the backstop
//
// Inside one transaction: `SELECT id FROM providers WHERE id = ? FOR UPDATE`,
// re-check the dedupe key, re-check the overlap, then insert. Every
// reservation for one provider serialises on that lock, so a second racer
// re-reads the window AFTER the first has committed and sees its row. That is
// what makes "at most one winner per slot" a property of the store rather than
// of the caller.
//
// The lock and the table's own exclusion constraint are BOTH kept, on purpose
// (ADR-007 `Amendment 2026-10-04` §M7). They answer different questions: the
// lock answers "who lost, and what do we tell them" — it elects, and its
// re-read attributes the winner; the constraint answers "can the table ever
// hold two overlapping occupying rows at all", independently of which code
// path writes and independently of the isolation level in force. Migration
// `000030_bookings_slot_exclusion` therefore no longer needs this function to
// be the sole enforcement point, and the comment that once said it "needs no
// exclusion constraint (which would be a new DDL object the migration lane
// does not own here)" is superseded: that DDL object now exists, and this
// lock is retained for the attribution, not for the exclusion.
//
// The lock's cost is bounded and worth naming: two bookings for the SAME
// provider serialise even for disjoint windows. That is a throughput ceiling
// on one provider's booking rate, and it is the right trade for a guarantee
// that is correct across processes. A finer-grained lock (a per-window
// advisory lock keyed by provider+day) is a later optimisation if the
// contention shows up in production, and it would change only this function.
//
// # ORDER MATTERS: the dedupe read is read TWICE, and both reads are load-bearing
//
// Step 1 reads the key BEFORE the provider lock, so a pure replay — one that
// already resolved in an earlier, committed call — never queues behind the
// lock. Step 3 reads it AGAIN, AFTER the lock is held, and that second read is
// what makes the dedupe race-safe rather than merely usually-correct.
//
// The race step 1 alone loses: two racers carry the same key, both read it
// before the winner commits, both miss; the winner commits and the loser then
// takes the lock, finds the winner's row in the overlap re-check, and is told
// `SlotUnavailable` — a genuine duplicate of its own booking reported as a
// lost slot. Safe (no second row, no other caller's data) but wrong for the
// retry contract: a client whose first response was lost would learn "slot
// unavailable" instead of "your booking".
//
// Step 3 closes it because the lock is what makes the winner VISIBLE. Once the
// loser holds the provider lock, the winner's transaction has committed, and
// under READ COMMITTED the re-read is a fresh statement with a fresh snapshot,
// so it SEES the winner's committed row. The two steps together then mean:
// a duplicate either resolves on step 1 without taking the lock, or resolves
// on step 3 having serialised behind the winner — and never falls through to
// the overlap re-check, which is where a duplicate used to be misreported.
//
// SCOPE OF THE GUARANTEE, stated rather than implied: step 3 orders racers only
// when they hold the SAME provider lock, which for one idempotency key means
// the same provider. Two requests sharing a key across DIFFERENT providers
// hold different locks, so step 3 cannot order them — but their windows can
// never collide on the exclusion constraint either, because it is scoped per
// `provider_id`, so their insert fails the UNIQUE index instead and the
// post-transaction `ErrDuplicateKey` re-read below returns the original row.
// Every duplicate therefore lands on the original booking, by one mechanism or
// the other.
//
// This is the same distinction `mapStoreError` draws between `23P01` and
// `23505`, and it is why losing the slot cannot be reported to a caller that
// already owns it.
func (s *BunStore) ReservePending(ctx context.Context, rec Record) (ReserveOutcome, error) {
	keys, err := recordKeys(rec)
	if err != nil {
		return ReserveOutcome{}, err
	}
	stored, err := StoredStatus(rec.Status)
	if err != nil {
		return ReserveOutcome{}, err
	}
	var out ReserveOutcome
	err = s.withTenant(ctx, rec.Kid, func(ctx context.Context, tx bun.Tx) error {
		// 1. Idempotency first — the cheap path, taken before the lock so a
		// resolved replay does not serialise behind the provider row.
		if rec.IdempotencyKey != "" {
			id, found, err := loadBookingIDByKey(ctx, tx, rec.IdempotencyKey)
			switch {
			case err != nil:
				return err
			case found:
				out = ReserveOutcome{BookingID: id, Deduplicated: true}
				return nil
			}
		}

		// 2. Serialise every reservation for this provider.
		var locked struct {
			ID uuid.UUID
		}
		if err := tx.NewRaw(providerLockQuery, keys.providerID).Scan(ctx, &locked); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		// 3. Idempotency AGAIN, now inside the serialisation. Holding the
		// lock means every racer for this provider has already committed or
		// rolled back, so this read sees the winner's row and a duplicate
		// receives the original booking instead of losing the slot it was
		// always going to be handed.
		if rec.IdempotencyKey != "" {
			id, found, err := loadBookingIDByKey(ctx, tx, rec.IdempotencyKey)
			switch {
			case err != nil:
				return err
			case found:
				out = ReserveOutcome{BookingID: id, Deduplicated: true}
				return nil
			}
		}

		// 4. Re-check the overlap inside the serialisation.
		occupying, err := occupyingStoredStatuses()
		if err != nil {
			return err
		}
		var holder struct {
			ID uuid.UUID
		}
		err = tx.NewRaw(slotConflictQuery, slotConflictArgs(keys.providerID, occupying, rec.SlotStart, rec.SlotEnd)...).Scan(ctx, &holder)
		switch {
		case err == nil:
			// Someone holds it: no row is written, so there is no orphan
			// for a caller to compensate.
			out = ReserveOutcome{SlotUnavailable: true}
			return nil
		case errors.Is(err, sql.ErrNoRows):
			// free
		default:
			return err
		}

		// 5. Write the PENDING row that occupies the slot. This is the only
		// statement the exclusion constraint can refuse, and it refuses it
		// here rather than in the overlap re-check above only when that
		// re-check was working from a snapshot older than the winner's
		// commit — i.e. above READ COMMITTED (ADR-007 §M3). The transaction
		// rolls back, so the loser owns nothing either way.
		if err := insertBooking(ctx, tx, keys, stored, rec); err != nil {
			return err
		}
		out = ReserveOutcome{BookingID: keys.id.String()}
		return nil
	})
	if err != nil {
		// The fold comes FIRST, and that order is load-bearing rather than
		// incidental. `withTenant` returns the closure's error UNMAPPED, so at
		// this point `err` is whatever the driver raised — a raw
		// `*pgconn.PgError` carrying `23505`, which does not wrap any sentinel
		// in this package. Testing `errors.Is(err, ErrDuplicateKey)` against it
		// is therefore always false, which is how the re-read below sat at
		// `count=0` and then turned out to be unreachable: a duplicate racing a
		// same-key create for a DIFFERENT provider (so step 3's provider lock
		// cannot order them) was answered ErrDuplicateKey — a 409
		// `idempotency-key-taken` for a booking the caller already owns —
		// while this function's own doc comment promised the original row.
		// `mapStoreError` passes every sentinel through unchanged, so folding
		// first and testing the folded value cannot alter which error any other
		// branch sees; it only makes the two branches below testable at all.
		mapped := mapStoreError(err)
		if errors.Is(mapped, ErrDuplicateKey) {
			// The UNIQUE index on idempotency_key fired: a concurrent
			// create with the same key won. Re-read so the caller replays
			// the original row instead of reporting a conflict. The read runs
			// OUTSIDE the rolled-back transaction, on a fresh statement, which
			// is why it can see a row this transaction could never see.
			if existing, found, findErr := s.FindByIdempotencyKey(ctx, rec.Kid, rec.IdempotencyKey); findErr == nil && found {
				return ReserveOutcome{BookingID: existing.ID, Deduplicated: true}, nil
			}
		}
		if lost, ok := lostElectionOutcome(mapped); ok {
			// The constraint refused the row (SQLSTATE 23P01). Reported as
			// the SAME outcome the in-transaction overlap re-check returns,
			// so a lost election is one shape for every caller of this port
			// and validateReserveOutcome still holds — and so a caller that
			// reaches here can never be handed a booking id it did not win.
			// Nothing was written: the statement failed and the enclosing
			// transaction rolled back.
			return lost, nil
		}
		return ReserveOutcome{}, mapped
	}
	if err := validateReserveOutcome(out); err != nil {
		return ReserveOutcome{}, err
	}
	return out, nil
}

// lostElectionOutcome converts a MAPPED store failure into the lost-election
// outcome, and reports whether the failure was one.
//
// It is named rather than inlined because "which driver refusals mean the
// caller lost the slot" is a contract, not an implementation detail, and the
// contract has a sharp edge: inside a reservation, SQLSTATE `23P01` means "the
// table refused your overlapping row" and is the SAME fact the election's
// overlap re-check reports as `SlotUnavailable`, while `23505` means "your
// idempotency token is taken" (resolved above by re-reading the key) and
// `40001` is retryable infrastructure that means nothing about the slot. Only
// the first of the three is a lost election, and a fold that widened it would
// tell a caller to pick a different window when a retry of the same one is
// correct.
//
// The outcome it returns is validated here, at the seam that mints it, so a
// caller of SagaStore.ReservePending can never receive an outcome the port
// forbids (SagaStore: a lost election carries no booking id and is never a
// dedupe).
func lostElectionOutcome(mapped error) (ReserveOutcome, bool) {
	if !errors.Is(mapped, ErrSlotUnavailable) {
		return ReserveOutcome{}, false
	}
	out := ReserveOutcome{SlotUnavailable: true}
	if err := validateReserveOutcome(out); err != nil {
		return ReserveOutcome{}, false
	}
	return out, true
}

// loadBookingByKey loads one row by its namespaced idempotency key.
func loadBookingByKey(ctx context.Context, tx bun.Tx, idempotencyKey string) (bunBookingRow, bool, error) {
	var row bunBookingRow
	if err := tx.NewRaw(bookingByKeyQuery, idempotencyKey).Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return bunBookingRow{}, false, nil
		}
		return bunBookingRow{}, false, err
	}
	return row, true, nil
}

// loadBookingIDByKey resolves a namespaced idempotency key to a booking id —
// the whole of what ReservePending's two dedupe reads need.
//
// It is the same statement as loadBookingByKey, deliberately: the row is
// loaded through that helper rather than through a one-field projection
// because Bun maps EVERY returned column onto a struct field, so scanning the
// multi-column statement into a struct holding only ID would be a scan error,
// not a narrowing. One statement, two call sites, and no second spelling of
// the dedupe read to drift.
func loadBookingIDByKey(ctx context.Context, tx bun.Tx, idempotencyKey string) (string, bool, error) {
	row, found, err := loadBookingByKey(ctx, tx, idempotencyKey)
	if err != nil || !found {
		return "", found, err
	}
	return row.ID.String(), true, nil
}

// parseEntityKey parses one uuid entity key.
//
// It refuses a malformed key before any statement runs, which also
// guarantees the value Bun inlines is a well-formed uuid constant: Bun
// v1.2.18 inlines `?` arguments as quoted literals rather than bind
// placeholders, so a caller-supplied string would otherwise reach the SQL
// text.
func parseEntityKey(value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, errors.New("entity key is empty")
	}
	parsed, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("entity key is not a uuid: %w", err)
	}
	if parsed == uuid.Nil {
		// The nil uuid parses cleanly and is not a legitimate entity key:
		// every real entity id is server-generated. Allowing it would
		// silently address the "zero" row on every insert.
		return uuid.Nil, errors.New("entity key is the nil uuid")
	}
	return parsed, nil
}
