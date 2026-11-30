package server

import (
	"errors"
	"sync"
	"testing"

	"github.com/csprng/core/internal/booking"
)

// Hermetic tests for the dev deposit expectation. No Postgres venue, no
// sqlmock and no infra: the seam contract is exercised over a BunStore built
// with a nil handle, whose ExpectedDeposit consults only the injected
// resolver and never issues SQL.

func TestDevDepositExpectation_DeterministicAndOverride(t *testing.T) {
	ctx := t.Context()
	d := NewDevDepositExpectation()

	got, err := d.ExpectedDeposit(ctx, "tid-alpha", "booking-1")
	if err != nil {
		t.Fatalf("default ExpectedDeposit: %v", err)
	}
	if got != (booking.Money{AmountMinor: 5000, Currency: "USD"}) {
		t.Fatalf("default deposit = %+v, want 5000 USD", got)
	}
	t.Logf("fixture=%d/%s", got.AmountMinor, got.Currency)

	override := booking.Money{AmountMinor: 7777, Currency: "USD"}
	if err := d.Set(ctx, "tid-alpha", "booking-1", override); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err = d.ExpectedDeposit(ctx, "tid-alpha", "booking-1")
	if err != nil || got != override {
		t.Fatalf("override deposit = %+v / %v, want %+v", got, err, override)
	}
	// A different key keeps the fixture: the map is keyed by kid:bookingID.
	other, err := d.ExpectedDeposit(ctx, "tid-beta", "booking-1")
	if err != nil || other != (booking.Money{AmountMinor: 5000, Currency: "USD"}) {
		t.Fatalf("other key deposit = %+v / %v, want 5000 USD", other, err)
	}

	// Concurrent overrides must not race: the last writer for a single key
	// wins and every read sees one complete Money value.
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			m := booking.Money{AmountMinor: int64(8000 + i), Currency: "USD"}
			if err := d.Set(ctx, "tid-gamma", "booking-2", m); err != nil {
				t.Errorf("concurrent Set: %v", err)
			}
			if _, err := d.ExpectedDeposit(ctx, "tid-gamma", "booking-2"); err != nil {
				t.Errorf("concurrent ExpectedDeposit: %v", err)
			}
		}(i)
	}
	wg.Wait()
	final, err := d.ExpectedDeposit(ctx, "tid-gamma", "booking-2")
	if err != nil || final.Currency != "USD" || final.AmountMinor < 8000 || final.AmountMinor > 8031 {
		t.Fatalf("concurrent result = %+v / %v, want one of 8000..8031 USD", final, err)
	}
	t.Logf("concurrentOverride=%d/%s", final.AmountMinor, final.Currency)
}

func TestDevDepositExpectation_SeamContract(t *testing.T) {
	ctx := t.Context()
	const kid = "tid-alpha"
	const bookingID = "booking-1"

	// (a) A resolver wired into the durable store answers A1's amount
	// expectation from the fixture. The nil DB proves no SQL is involved.
	wired := booking.NewBunStore(nil, booking.WithDepositResolver(NewDevDepositExpectation()))
	m, err := wired.ExpectedDeposit(ctx, kid, bookingID)
	if err != nil {
		t.Fatalf("wired ExpectedDeposit: %v", err)
	}
	if m != (booking.Money{AmountMinor: 5000, Currency: "USD"}) {
		t.Fatalf("wired deposit = %+v, want 5000 USD", m)
	}
	t.Logf("wiredResolverAnswers=true deposit=%d/%s", m.AmountMinor, m.Currency)

	// (b) A bare store still refuses: the fix does not make A1 assume an
	// amount globally, and production wiring keeps its fail-closed behavior.
	bare := booking.NewBunStore(nil)
	if _, err := bare.ExpectedDeposit(ctx, kid, bookingID); !errors.Is(err, booking.ErrDepositUnknown) {
		t.Fatalf("bare store ExpectedDeposit = %v, want ErrDepositUnknown", err)
	}
	t.Logf("bareStoreRefused=true")
}
