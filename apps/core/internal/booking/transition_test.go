package booking

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Terminal-state stability (TKT-188c AC3) at the level where it has to be
// structural: the WRITE itself.
//
// The expected-state mechanism (a transition applies only when the row is in
// From) is not enough, and that is the whole reason these tests exist. It
// refuses a stale From — a double-apply loses — but it PERMITS
// `EXPIRED → CONFIRMED` on an EXPIRED row, because the expected state
// matches. Terminal stability is therefore a separate rule, and it has to be
// enforced by every implementation of the write rather than by whichever
// caller remembered to check: a guard in one caller is a guard the next
// caller routes around.
//
// The acceptance bar is TestTerminals_Stable (terminals_test.go), which drives
// every path in the package. These are the unit-level proofs underneath it.

// TestCheckTransitionLegality walks the three rules over the whole closed
// vocabulary, including the pair a naive implementation gets wrong: a
// terminal row whose status MATCHES the requested From.
func TestCheckTransitionLegality(t *testing.T) {
	for _, s := range statusVocabulary() {
		t.Run(s.String(), func(t *testing.T) {
			// Rule 1: both endpoints canonical.
			if err := CheckTransitionLegality(s, "NONSENSE"); !errors.Is(err, ErrIllegalTransition) {
				t.Errorf("target outside the vocabulary = %v, want ErrIllegalTransition", err)
			}
			if err := CheckTransitionLegality("NONSENSE", s); !errors.Is(err, ErrIllegalTransition) {
				t.Errorf("source outside the vocabulary = %v, want ErrIllegalTransition", err)
			}
			// Rule 2: never a self-transition.
			if err := CheckTransitionLegality(s, s); !errors.Is(err, ErrIllegalTransition) {
				t.Errorf("%s -> %s = %v, want ErrIllegalTransition", s, s, err)
			}
			// Rule 3: no outgoing edge from a terminal state — including to
			// itself being a different state, which the self-transition rule
			// does not cover.
			for _, to := range statusVocabulary() {
				err := CheckTransitionLegality(s, to)
				switch {
				case s == to:
					// covered by rule 2
				case s.IsTerminal():
					if !errors.Is(err, ErrIllegalTransition) {
						t.Errorf("%s -> %s = %v, want ErrIllegalTransition (terminal source)", s, to, err)
					}
				case err != nil:
					t.Errorf("%s -> %s = %v, want nil (this function does not enumerate edges)", s, to, err)
				}
			}
		})
	}
}

// TestCheckTransitionLegality_RefusalNamesTheStateNotAValue checks the
// message discipline the package's errors follow: the refusal may name the
// STATE (a closed vocabulary word) and never a stored value.
func TestCheckTransitionLegality_RefusalNamesTheStateNotAValue(t *testing.T) {
	err := CheckTransitionLegality(StatusExpired, StatusConfirmed)
	if err == nil {
		t.Fatal("a terminal source was accepted")
	}
	if !strings.Contains(err.Error(), string(StatusExpired)) {
		t.Errorf("refusal %q does not name the terminal state it refused", err)
	}
	for _, leak := range []string{"secret", "token", "@", "booking:create:"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("refusal %q carries %q", err, leak)
		}
	}
}

// TestMemoryStore_TransitionRefusesTerminalSource is the fake-store half of
// the same rule, driven through the store port directly — the way a future
// caller would reach it, without any domain guard in the way.
func TestMemoryStore_TransitionRefusesTerminalSource(t *testing.T) {
	for _, terminal := range []Status{StatusExpired, StatusCancelled, StatusReleased, StatusCompleted} {
		t.Run(terminal.String(), func(t *testing.T) {
			store := NewMemoryStore()
			id := NewBookingID()
			store.SeedRow(Record{
				ID: id, Kid: fixtureKid, OrgID: fixtureOrg,
				ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
				SlotStart: fixtureNow, SlotEnd: fixtureNow.Add(time.Hour),
				Status: terminal, CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
			})
			for _, to := range statusVocabulary() {
				if to == terminal {
					continue
				}
				_, err := store.Transition(context.Background(), fixtureKid, id, Transition{
					From: terminal, To: to, At: fixtureNow.Add(time.Minute),
				})
				if !errors.Is(err, ErrIllegalTransition) {
					t.Fatalf("%s -> %s = %v, want ErrIllegalTransition", terminal, to, err)
				}
			}
			// Nothing was written: no history entry, no timestamp, no status.
			if n := len(store.History()); n != 0 {
				t.Errorf("a refused terminal transition recorded %d history entries, want 0", n)
			}
			rec, ok := store.Row(id)
			if !ok || rec.Status != terminal {
				t.Fatalf("row status = %v, want %q unchanged", rec.Status, terminal)
			}
			if rec.ConfirmedAt != nil || rec.CancelledAt != nil {
				t.Errorf("a refused terminal transition stamped a timestamp: %+v", rec)
			}
		})
	}
}

// TestBunStore_TransitionRefusesTerminalSource is the durable adapter's half,
// asserted on the rendered statement rather than against a live venue: the
// guard runs before any transaction, so an adapter with no database at all
// still refuses. That is the property worth pinning — the refusal cannot
// depend on a row being reachable.
func TestBunStore_TransitionRefusesTerminalSource(t *testing.T) {
	store := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()))
	for _, terminal := range []Status{StatusExpired, StatusCancelled, StatusReleased, StatusCompleted} {
		for _, to := range statusVocabulary() {
			if to == terminal {
				continue
			}
			_, err := store.Transition(context.Background(), fixtureKid, NewBookingID(), Transition{
				From: terminal, To: to, At: fixtureNow,
			})
			if !errors.Is(err, ErrIllegalTransition) {
				t.Errorf("%s -> %s = %v, want ErrIllegalTransition", terminal, to, err)
			}
		}
	}
}

// TestBunStoreItest_TerminalRowRefusesEveryOutgoingEdge is the venue-backed
// half: against a real row, not just the pre-flight guard. It skips without
// an armed venue (see the venue contract in bun_store_integration_test.go).
func TestBunStoreItest_TerminalRowRefusesEveryOutgoingEdge(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	for _, terminal := range []Status{StatusExpired, StatusCancelled, StatusReleased} {
		t.Run(terminal.String(), func(t *testing.T) {
			rec := f.record(f.slotStart())
			rec.Status = terminal
			if err := f.store.Insert(ctx, rec); err != nil {
				t.Fatalf("seed a %s row: %v", terminal, err)
			}
			for _, to := range statusVocabulary() {
				if to == terminal {
					continue
				}
				_, err := f.store.Transition(ctx, f.tenantID, rec.ID, Transition{
					From: terminal, To: to, At: time.Now().UTC(),
				})
				if !errors.Is(err, ErrIllegalTransition) {
					t.Fatalf("%s -> %s = %v, want ErrIllegalTransition", terminal, to, err)
				}
			}
			// The durable row is untouched, and still frees its slot.
			got, err := f.store.Get(ctx, f.tenantID, rec.ID)
			if err != nil {
				t.Fatalf("re-read: %v", err)
			}
			if got.Status != terminal {
				t.Errorf("stored status = %q, want %q", got.Status, terminal)
			}
			if got.Status.OccupiesSlot() {
				t.Errorf("%s reports its slot occupied", terminal)
			}
			if _, found, err := f.store.FindSlotConflict(ctx, f.tenantID, f.providerID, rec.SlotStart, rec.SlotEnd); err != nil {
				t.Fatalf("FindSlotConflict: %v", err)
			} else if found {
				t.Errorf("a %s row still occupies its slot on the durable read", terminal)
			}
		})
	}
}
