package booking

import "testing"

func TestEnvelopeBookingIDValidation(t *testing.T) {
	cases := []struct {
		in   string
		ok   bool
	}{
		{"abc", true},
		{"", false},
		{"  abc", false},
		{"abc  ", false},
		{string([]byte{0x01}), false},
	}
	for _, c := range cases {
		err := validateBookingID(c.in)
		if c.ok && err != nil {
			t.Fatalf("expected ok for %q: %v", c.in, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("expected err for %q", c.in)
		}
	}
}