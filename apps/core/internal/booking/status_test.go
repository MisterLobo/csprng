package booking

import "testing"

// The boundary mapping is the one place the canonical vocabulary meets
// the stored one, so these are structural tests: totality, reversibility,
// and the state-machine predicates.
func TestStatus_BoundaryMapping(t *testing.T) {
	t.Run("every canonical state has a stored token and back", func(t *testing.T) {
		all := statusVocabulary()
		if len(all) != 8 {
			t.Fatalf("canonical vocabulary holds %d states, want the 8 of ADR-007 §2.3", len(all))
		}
		seen := make(map[string]Status, len(all))
		for _, s := range all {
			stored, err := StoredStatus(s)
			if err != nil {
				t.Fatalf("StoredStatus(%s): %v", s, err)
			}
			if stored != lower(s) {
				t.Errorf("StoredStatus(%s) = %q, want the lowercase token %q", s, stored, lower(s))
			}
			if prev, dup := seen[stored]; dup {
				t.Errorf("stored token %q is shared by %s and %s", stored, prev, s)
			}
			seen[stored] = s
			back, err := CanonicalStatus(stored)
			if err != nil {
				t.Fatalf("CanonicalStatus(%q): %v", stored, err)
			}
			if back != s {
				t.Errorf("CanonicalStatus(%q) = %s, want %s", stored, back, s)
			}
		}
	})

	t.Run("canonical input round-trips too", func(t *testing.T) {
		for _, s := range statusVocabulary() {
			back, err := CanonicalStatus(s.String())
			if err != nil {
				t.Fatalf("CanonicalStatus(%q): %v", s, err)
			}
			if back != s {
				t.Errorf("CanonicalStatus(%q) = %s, want %s", s, back, s)
			}
		}
	})

	t.Run("unknown values are refused, never guessed", func(t *testing.T) {
		for _, stored := range []string{"", "  ", "slot", "hold", "confirm", "cancel", "no-show", "PENDINGISH", "held "} {
			if got, err := CanonicalStatus(stored); err == nil {
				t.Errorf("CanonicalStatus(%q) = %s, want an error", stored, got)
			}
		}
		if _, err := StoredStatus(Status("HELD_MOMENT")); err == nil {
			t.Error("StoredStatus accepted a state outside the vocabulary")
		}
	})

	t.Run("terminal set matches ADR-007 §2.3", func(t *testing.T) {
		terminal := map[Status]bool{
			StatusExpired:   true,
			StatusCancelled: true,
			StatusReleased:  true,
			StatusCompleted: true,
			// NO_SHOW has an outgoing NO_SHOW → CANCELLED edge, so it is
			// explicitly NOT terminal. Getting this wrong would freeze a
			// no-show booking forever.
			StatusNoShow:    false,
			StatusPending:   false,
			StatusHeld:      false,
			StatusConfirmed: false,
		}
		for s, want := range terminal {
			if got := s.IsTerminal(); got != want {
				t.Errorf("%s.IsTerminal() = %v, want %v", s, got, want)
			}
		}
	})

	t.Run("slot occupancy covers the pre-session states only", func(t *testing.T) {
		occupying := map[Status]bool{
			StatusPending:   true,
			StatusHeld:      true,
			StatusConfirmed: true,
			StatusExpired:   false,
			StatusCancelled: false,
			StatusReleased:  false,
			StatusCompleted: false,
			StatusNoShow:    false,
		}
		for s, want := range occupying {
			if got := s.OccupiesSlot(); got != want {
				t.Errorf("%s.OccupiesSlot() = %v, want %v", s, got, want)
			}
		}
	})

	t.Run("Statuses is a sorted copy", func(t *testing.T) {
		got := Statuses()
		if len(got) != 8 {
			t.Fatalf("Statuses() holds %d states, want 8", len(got))
		}
		for i := 1; i < len(got); i++ {
			if got[i-1] > got[i] {
				t.Fatalf("Statuses() is not sorted: %s before %s", got[i-1], got[i])
			}
		}
		got[0] = Status("tampered")
		if Statuses()[0] == Status("tampered") {
			t.Error("Statuses() exposed its backing array")
		}
	})

	t.Run("IsValid and String", func(t *testing.T) {
		if !StatusPending.IsValid() {
			t.Error("PENDING is not valid")
		}
		if Status("").IsValid() || Status("pending").IsValid() {
			t.Error("a lowercase or empty value counted as canonical-valid")
		}
		if StatusPending.String() != "PENDING" {
			t.Errorf("String() = %q, want PENDING", StatusPending.String())
		}
	})
}

func TestMustStoredStatus(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("MustStoredStatus did not panic on a state outside the vocabulary")
		}
	}()
	_ = MustStoredStatus(Status("NOT_A_STATE"))
}

func lower(s Status) string {
	out := []rune(s.String())
	for i, r := range out {
		if r >= 'A' && r <= 'Z' {
			out[i] = r + ('a' - 'A')
		}
	}
	return string(out)
}
