package feeunits

import (
	"context"
	"database/sql"
	"testing"
)

// fakeStore is the in-memory seam: no DSN, no venue. It records every write
// so a bad-row run can assert that no write was issued at all.
type fakeStore struct {
	rows          []Row
	minorWrites   map[string]int64
	decimalWrites map[string]string
	readErr       error
}

func newFake(rows ...Row) *fakeStore {
	return &fakeStore{rows: rows, minorWrites: map[string]int64{}, decimalWrites: map[string]string{}}
}

func (f *fakeStore) Read(context.Context) ([]Row, error) { return f.rows, f.readErr }
func (f *fakeStore) WriteMinor(_ context.Context, id string, v int64) error {
	f.minorWrites[id] = v
	return nil
}
func (f *fakeStore) WriteDecimal(_ context.Context, id string, v string) error {
	f.decimalWrites[id] = v
	return nil
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

func TestMinorUnitsExact(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{"0", 0}, {"0.00", 0}, {"2.50", 250}, {"2.5", 250}, {"12.50", 1250},
		{"25", 2500}, {"100.00", 10000}, {"999999999.99", 99999999999},
	}
	for _, c := range cases {
		got, err := MinorUnits(c.raw)
		if err != nil || got != c.want {
			t.Fatalf("MinorUnits(%q) = %d, %v; want %d, nil", c.raw, got, err, c.want)
		}
	}
}

func TestMinorUnitsRefusesMalformed(t *testing.T) {
	for _, raw := range []string{"", "-1.00", "+1.00", "1.2.3", "abc", "1.234", ".50", "1000000000.00", "1234567890.00"} {
		if got, err := MinorUnits(raw); err == nil {
			t.Fatalf("MinorUnits(%q) = %d, nil; want refusal", raw, got)
		}
	}
}

func TestIntegerUnits(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want int64
	}{
		{"250.00", 250}, {"1250.0", 1250}, {"99999999999.00", 99999999999}, {"0.00", 0},
	} {
		got, err := IntegerUnits(c.raw)
		if err != nil || got != c.want {
			t.Fatalf("IntegerUnits(%q) = %d, %v; want %d, nil", c.raw, got, err, c.want)
		}
	}
	for _, raw := range []string{"2.50", "250.50", "-250.00", "abc"} {
		if got, err := IntegerUnits(raw); err == nil {
			t.Fatalf("IntegerUnits(%q) = %d, nil; want refusal", raw, got)
		}
	}
}

func TestMajorUnitsInverse(t *testing.T) {
	cases := []struct {
		minor int64
		want  string
	}{
		{0, "0.00"}, {250, "2.50"}, {1250, "12.50"}, {99999999999, "999999999.99"},
	}
	for _, c := range cases {
		got, err := MajorUnits(c.minor)
		if err != nil || got != c.want {
			t.Fatalf("MajorUnits(%d) = %q, %v; want %q, nil", c.minor, got, err, c.want)
		}
	}
}

func TestTransformExactAndFailClosed(t *testing.T) {
	ctx := context.Background()

	t.Run("valid rows stage exactly", func(t *testing.T) {
		source := newFake(
			Row{ID: "a", FeeKind: "fixed", FeeValue: nullStr("2.50")},
			Row{ID: "b", FeeKind: "percent", FeeValue: nullStr("12.50")},
			Row{ID: "c", FeeKind: "fixed", FeeValue: nullStr("999999999.99")},
		)
		staging := newFake()
		n, err := Transform(ctx, source, staging)
		if err != nil || n != 3 {
			t.Fatalf("Transform = %d, %v; want 3, nil", n, err)
		}
		want := map[string]int64{"a": 250, "b": 1250, "c": 99999999999}
		for id, v := range want {
			if staging.minorWrites[id] != v {
				t.Fatalf("row %s = %d, want %d", id, staging.minorWrites[id], v)
			}
		}
	})

	bad := []struct {
		name string
		row  Row
	}{
		{"negative", Row{ID: "bad", FeeKind: "fixed", FeeValue: nullStr("-1.00")}},
		{"out_of_bound", Row{ID: "bad", FeeKind: "fixed", FeeValue: nullStr("1000000000.00")}},
		{"percent_above_100", Row{ID: "bad", FeeKind: "percent", FeeValue: nullStr("101.00")}},
		{"null", Row{ID: "bad", FeeKind: "fixed", FeeValue: sql.NullString{Valid: false}}},
		{"unparseable", Row{ID: "bad", FeeKind: "fixed", FeeValue: nullStr("abc")}},
	}
	for _, tc := range bad {
		t.Run(tc.name+" aborts with no writes", func(t *testing.T) {
			source := newFake(
				Row{ID: "good", FeeKind: "fixed", FeeValue: nullStr("2.50")},
				tc.row,
			)
			staging := newFake()
			if _, err := Transform(ctx, source, staging); err == nil {
				t.Fatal("Transform accepted a bad row")
			}
			if len(staging.minorWrites) != 0 {
				t.Fatalf("bad-row run staged %d row(s): %v", len(staging.minorWrites), staging.minorWrites)
			}
		})
	}
}

func TestPromoteAndInverse(t *testing.T) {
	ctx := context.Background()
	staging := newFake(
		Row{ID: "a", FeeKind: "fixed", FeeValue: nullStr("250.00")},
		Row{ID: "b", FeeKind: "percent", FeeValue: nullStr("1250.00")},
		Row{ID: "c", FeeKind: "fixed", FeeValue: nullStr("99999999999.00")},
	)
	target := newFake()
	n, err := Promote(ctx, staging, target)
	if err != nil || n != 3 {
		t.Fatalf("Promote = %d, %v; want 3, nil", n, err)
	}
	for id, want := range map[string]int64{"a": 250, "b": 1250, "c": 99999999999} {
		if target.minorWrites[id] != want {
			t.Fatalf("promoted row %s = %d, want %d", id, target.minorWrites[id], want)
		}
	}

	source := newFake(
		Row{ID: "a", FeeKind: "fixed", FeeValue: nullStr("250.00")},
		Row{ID: "b", FeeKind: "percent", FeeValue: nullStr("1250.00")},
		Row{ID: "c", FeeKind: "fixed", FeeValue: nullStr("0.00")},
	)
	dest := newFake()
	n, err = Inverse(ctx, source, dest)
	if err != nil || n != 3 {
		t.Fatalf("Inverse = %d, %v; want 3, nil", n, err)
	}
	for id, want := range map[string]string{"a": "2.50", "b": "12.50", "c": "0.00"} {
		if dest.decimalWrites[id] != want {
			t.Fatalf("inverted row %s = %q, want %q", id, dest.decimalWrites[id], want)
		}
	}

	bad := newFake(Row{ID: "good", FeeKind: "fixed", FeeValue: nullStr("250.00")},
		Row{ID: "bad", FeeKind: "fixed", FeeValue: sql.NullString{Valid: false}})
	dest2 := newFake()
	if _, err := Inverse(ctx, bad, dest2); err == nil {
		t.Fatal("Inverse accepted a NULL row")
	}
	if len(dest2.decimalWrites) != 0 {
		t.Fatalf("bad-row inverse wrote %d row(s)", len(dest2.decimalWrites))
	}
}
