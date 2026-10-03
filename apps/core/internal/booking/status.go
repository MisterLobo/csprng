package booking

import (
	"fmt"
)

// Status is the CANONICAL booking state vocabulary of ADR-007 §2.3,
// UPPER_SNAKE as written in the state machine and in the accepted
// 2026-09-22 appendix A5.
//
// The canonical form is what every Go signature, decision, error code
// and event name in this package speaks. It is NEVER what a row holds:
// the stored form is lowercase and crosses the boundary only through
// StoredStatus / CanonicalStatus below, so the vocabulary lives in
// exactly one place (ADR-007 A5 "one place" reconciliation; see the
// TKT-188a Decision log).
type Status string

// The eight ADR-007 §2.3 states. NO_SHOW is included even though this
// slice never writes it: the enum is the state machine, and a partial
// enum is what let the pre-2026-10-03 vocabulary drift.
const (
	StatusPending   Status = "PENDING"
	StatusHeld      Status = "HELD"
	StatusConfirmed Status = "CONFIRMED"
	StatusExpired   Status = "EXPIRED"
	StatusCancelled Status = "CANCELLED"
	StatusReleased  Status = "RELEASED"
	StatusCompleted Status = "COMPLETED"
	StatusNoShow    Status = "NO_SHOW"
)

// allStatuses is the closed vocabulary. Both mapping directions are
// total over exactly this set, which is what makes the boundary
// round-trip lossless (see status_test.go).
var allStatuses = []Status{
	StatusPending,
	StatusHeld,
	StatusConfirmed,
	StatusExpired,
	StatusCancelled,
	StatusReleased,
	StatusCompleted,
	StatusNoShow,
}

// IsValid reports whether s is a member of the closed vocabulary.
// Unknown values deny by default: a state this package cannot name is a
// state it refuses to transition into or out of.
func (s Status) IsValid() bool {
	for _, known := range allStatuses {
		if s == known {
			return true
		}
	}
	return false
}

// String returns the canonical UPPER_SNAKE form.
func (s Status) String() string { return string(s) }

// IsTerminal reports whether s has no outgoing transition in ADR-007
// §2.3: EXPIRED, CANCELLED, RELEASED and COMPLETED. NO_SHOW is NOT
// terminal — §2.3 gives it an outgoing NO_SHOW → CANCELLED edge.
//
// Terminal states are also the states that emit ZERO audit calls from
// the engine's own bookkeeping: a terminal row records no further
// transition event, because there is no further transition. This slice
// makes no audit call at all (see doc.go), so the rule it owes 188d is
// narrower and stronger: a transition whose target is terminal must not
// be able to acquire an audit emission by any path added later.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusExpired, StatusCancelled, StatusReleased, StatusCompleted:
		return true
	}
	return false
}

// OccupiesSlot reports whether a booking in state s still claims the
// provider's slot for conflict purposes.
//
// The engine has no slots table (ADR-007 §2.2 describes a soft-lock and
// the availability read path derives conflicts from booking rows — see
// availability.BookingMarker), so "the slot is held" is exactly "some
// row in a slot-occupying state overlaps the window". Only the
// pre-session states occupy: EXPIRED / CANCELLED / RELEASED / COMPLETED
// / NO_SHOW are all post-slot, and each of them must leave the slot
// bookable again — which is precisely what the reject endpoint asserts.
func (s Status) OccupiesSlot() bool {
	switch s {
	case StatusPending, StatusHeld, StatusConfirmed:
		return true
	}
	return false
}

// storedVocabulary is the lowercase form a row holds.
//
// WHY lowercase: the tenant bookings.status column is free TEXT with no
// CHECK constraint (migrations/000001_init.up.sql:96) and the whole
// repository writes lowercase state words for its other tenant tables
// (sessions lobby|live|ended, payments pending|charged|refunded|failed,
// table-schemas.md §Sessions/§Payments). Lowercase is the established
// stored convention; UPPER_SNAKE is the ADR's canonical vocabulary.
// The mapping below is the single boundary between them.
//
// RECONCILIATION IS OPEN, and deliberately so: the parent ticket names
// backend-lead as owner with the architect accepting and database-lead
// migrating the status-enum reconciliation, and records the
// seed.go / table-schemas.md `slot|hold|confirm|cancel|no-show` leg as
// DECAYED and dropped as authority. That legacy 5-value vocabulary
// cannot express RELEASED, EXPIRED, COMPLETED or NO_SHOW at all, so it
// is unusable for this state machine; the table below is the total
// lowercase rendering of the canonical 8 and it needs no DDL change
// (free TEXT column, no constraint, no migration). If the reconciliation
// lands a different stored vocabulary, this function is the only place
// that changes — see the TKT-188a Decision log and its open items.
//
// storedVocabulary maps canonical UPPER_SNAKE to the lowercase token.
var storedVocabulary = map[Status]string{
	StatusPending:   "pending",
	StatusHeld:      "held",
	StatusConfirmed: "confirmed",
	StatusExpired:   "expired",
	StatusCancelled: "cancelled",
	StatusReleased:  "released",
	StatusCompleted: "completed",
	StatusNoShow:    "no_show",
}

// StoredStatus maps a canonical status to the value a row holds.
// Unknown canonical values are an error, never a silent passthrough: a
// caller that cannot name the state must not write one.
func StoredStatus(s Status) (string, error) {
	stored, ok := storedVocabulary[s]
	if !ok {
		return "", fmt.Errorf("booking: %q is not a canonical booking status", string(s))
	}
	return stored, nil
}

// MustStoredStatus is StoredStatus for constants known to be in the
// closed vocabulary. It panics on an unknown value, which can only be a
// programming error in this package.
func MustStoredStatus(s Status) string {
	stored, err := StoredStatus(s)
	if err != nil {
		panic(err)
	}
	return stored
}

// CanonicalStatus maps a stored value back to the canonical form. It is
// the read-direction inverse of StoredStatus and is used when a row's
// state is compared against the state machine.
//
// Accepts the canonical form too: a store that has already been migrated,
// or a fixture written in canonical vocabulary, must not fail to load.
//
// NO TRIMMING, deliberately: a stored value carrying stray whitespace is
// a data defect, and normalising it here would hide the defect behind a
// successful transition. The same rule governs idempotency tokens — a
// server that quietly repairs its inputs cannot tell a client bug from a
// stored-value bug, so it refuses both.
func CanonicalStatus(stored string) (Status, error) {
	if stored == "" {
		return "", fmt.Errorf("booking: stored status is empty")
	}
	// Canonical passthrough (exact membership).
	direct := Status(stored)
	if direct.IsValid() {
		return direct, nil
	}
	for canonical, token := range storedVocabulary {
		if token == stored {
			return canonical, nil
		}
	}
	return "", fmt.Errorf("booking: stored status %q is not in the mapping table", stored)
}

// statusVocabulary returns the closed set in canonical form. Callers
// use it to enumerate the state machine (validation surfaces, tests).
func statusVocabulary() []Status {
	out := make([]Status, len(allStatuses))
	copy(out, allStatuses)
	return out
}
