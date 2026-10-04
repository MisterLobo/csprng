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
// transition event, because there is no further transition. The endpoints
// lane made no audit call at all (see doc.go), which left the rule owed to
// the terminal lane stated as "a transition whose TARGET is terminal must
// not be able to acquire an audit emission". That was the wrong end of the
// edge, and TKT-188c corrects it: the silence belongs to the SOURCE. A
// transition INTO a terminal state is a real transition with a real emitter
// row in TKT-143's matrix (`PENDING → EXPIRED` is `booking.expired`), while
// a transition OUT of one has no row to emit into at all — which is why
// CheckTransitionLegality refuses the source before any sink is reached.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusExpired, StatusCancelled, StatusReleased, StatusCompleted:
		return true
	}
	return false
}

// CheckTransitionLegality validates a (from, to) pair against the three
// rules that hold for EVERY ADR-007 §2.3 edge, and it is the structural
// half of terminal-state stability (TKT-188c AC3).
//
// The expected-state write (Store.Transition) is NOT sufficient on its own:
// it refuses a transition whose From does not match the row, which makes a
// double-apply impossible — but it happily performs `EXPIRED → CONFIRMED` on
// an EXPIRED row, because the expected state DOES match. The terminal
// property therefore needs its own check, and it needs it in EVERY
// implementation of the write, not only in the caller: a guard that lives in
// one caller is a guard a second caller can route around.
//
// The three rules:
//
//  1. BOTH ENDS ARE CANONICAL. A state outside the closed vocabulary is
//     refused rather than written, in either direction. This is the same
//     rule CanonicalStatus applies to a stored value, applied to a
//     requested one.
//  2. NOT A SELF-TRANSITION. `HELD → HELD` is not a transition; a retry
//     that believes it is one is reporting success for a write that did
//     nothing, which is how a double-apply hides.
//  3. THE SOURCE IS NOT TERMINAL. §2.3's four terminal rows carry no
//     outgoing edge, TKT-143's emitter matrix lists them as no-emit rows,
//     and TKT-141 S4-6 pins "terminal states emit zero" audit calls. A
//     booking that reached a terminal state is final.
//
// WHAT IT DELIBERATELY DOES NOT DO: it does not enumerate the legal EDGES.
// The remaining pair legality (is `HELD → CANCELLED` a thing?) belongs to
// §2.3's table, which the ADR lane owns; this function only enforces the
// rules that are true of every row of it. NO_SHOW is therefore NOT refused
// here — §2.3 gives it an outgoing `NO_SHOW → CANCELLED` edge, and a guard
// that treated "not one of the states this package writes" as terminal would
// forbid a legal transition.
//
// Every refusal wraps ErrIllegalTransition, so a caller that maps store
// errors to wire codes needs no new case: the domain layer answers 409.
func CheckTransitionLegality(from, to Status) error {
	if !from.IsValid() {
		return fmt.Errorf("%w: source state %q is not in the canonical vocabulary", ErrIllegalTransition, string(from))
	}
	if !to.IsValid() {
		return fmt.Errorf("%w: target state %q is not in the canonical vocabulary", ErrIllegalTransition, string(to))
	}
	if from == to {
		return fmt.Errorf("%w: %s to %s is not a transition", ErrIllegalTransition, from, to)
	}
	if from.IsTerminal() {
		return fmt.Errorf("%w: %s is terminal and has no outgoing transition", ErrIllegalTransition, from)
	}
	return nil
}

// OccupiesSlot reports whether a booking in state s still claims the
// provider's slot for conflict purposes.
//
// The engine has no slots table (ADR-007 §1.2, "Generated slots are not
// stored" — the availability read path derives conflicts from booking rows,
// see availability.BookingMarker), so "the slot is held" is exactly "some
// row in a slot-occupying state overlaps the window". Only the
// pre-session states occupy: EXPIRED / CANCELLED / RELEASED / COMPLETED
// / NO_SHOW are all post-slot, and each of them must leave the slot
// bookable again — which is precisely what the reject endpoint asserts.
//
// CITATION CORRECTION 2026-10-04 (backend-lead, TKT-213): this comment cited
// ADR-007 §2.2, which is the ASCII STATE DIAGRAM and mentions no table at all.
// §1.2 is the section that says slots are not stored, and it is also the section
// that renders into the table's `bookings_slot_no_overlap` predicate
// (ADR-007 `Amendment 2026-10-04` §M4/§M8). The ruling below is unchanged and
// was verified against HEAD; only the reference moved. The soft-lock wording
// this comment originally attributed to §2.2 lives at ADR-007:126 (§2.1's
// PENDING row), §3.1 step 4 (:230) and §4.2 (:455-465).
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
