// Package feeunits implements the Go-first data transform that re-encodes
// the landed numeric(11,2) booking-fee value into int64 INTEGER MINOR UNITS
// (ADR-012f, 2026-11-22 by-addition amendment A1-A4).
//
// The schema change itself is generated DDL from Bun's CreateSQLMigrations.
// The DATA change is this code: a Bun-ORM port/seam step that reads each
// stored two-decimal value as exact text, validates every row, converts with
// exact integer arithmetic (never float64), and only then writes. Any bad
// row aborts with an error before a single write is issued — fail-closed,
// no clamp, no warn-and-continue. The inverse divides by 100 back to the
// two-decimal representation after the generated down DDL restores a numeric
// column, so the pair is reversible without hand-written SQL.
package feeunits

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

const (
	// MaxFixedMinor is the ruled fixed bound 999,999,999.99 in minor units.
	MaxFixedMinor int64 = 99999999999
	// MaxPercentMinor is the ruled percent bound 100.00% in hundredths.
	MaxPercentMinor int64 = 10000
)

// Row is one persisted fee cell in its pre-transform (numeric) shape.
// FeeValue carries the exact decimal text from the column — a NULL value
// is deliberately representable so the transform can refuse it.
type Row struct {
	ID       string
	FeeKind  string
	FeeValue sql.NullString
}

// Store is the seam the transform drives. Read returns every row; the two
// write methods are split by the representation being written so the same
// port serves the up (integer minor units into numeric) and the down
// (two-decimal text into numeric) directions. Tests drive a fake; the
// production driver drives a Bun handle over pgx.
type Store interface {
	Read(ctx context.Context) ([]Row, error)
	WriteMinor(ctx context.Context, id string, minor int64) error
	WriteDecimal(ctx context.Context, id string, decimal string) error
}

// MinorUnits parses an exact two-decimal representation into integer minor
// units. It accepts only ASCII digits with at most one dot and at most two
// fraction digits — no sign, no exponent, no float path — and bounds the
// result to the ruled fixed maximum. "2.50" -> 250, "999999999.99" ->
// 99999999999. A numeric(11,2) column always emits exactly two decimals,
// but the shorter forms are accepted defensively with a zero fill.
func MinorUnits(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty fee value")
	}
	if s[0] == '-' || s[0] == '+' {
		return 0, fmt.Errorf("fee value %q carries a sign", raw)
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("fee value %q has more than one dot", raw)
	}
	whole := parts[0]
	if whole == "" || len(whole) > 9 {
		return 0, fmt.Errorf("fee value %q whole part out of range", raw)
	}
	for _, c := range whole {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("fee value %q is not decimal digits", raw)
		}
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("fee value %q whole part: %w", raw, err)
	}
	var frac int64
	if len(parts) == 2 {
		f := parts[1]
		if len(f) == 0 || len(f) > 2 {
			return 0, fmt.Errorf("fee value %q fraction out of range", raw)
		}
		for _, c := range f {
			if c < '0' || c > '9' {
				return 0, fmt.Errorf("fee value %q is not decimal digits", raw)
			}
		}
		switch len(f) {
		case 1:
			frac = int64(f[0]-'0') * 10
		case 2:
			frac = int64(f[0]-'0')*10 + int64(f[1]-'0')
		}
	}
	v := w*100 + frac
	if v < 0 || v > MaxFixedMinor {
		return 0, fmt.Errorf("fee value %q is outside 0..999999999.99", raw)
	}
	return v, nil
}

// IntegerUnits reads a value that the up transform already wrote as integer
// minor units into a numeric column ("250.00" means 250, not 25000). The
// fraction must be absent or all zeroes — a non-zero fraction means the row
// was never transformed and is refused, never silently reinterpreted. No
// float is involved.
func IntegerUnits(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty fee value")
	}
	if s[0] == '-' || s[0] == '+' {
		return 0, fmt.Errorf("fee value %q carries a sign", raw)
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("fee value %q has more than one dot", raw)
	}
	whole := parts[0]
	if whole == "" || len(whole) > 11 {
		return 0, fmt.Errorf("fee value %q whole part out of range", raw)
	}
	for _, c := range whole {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("fee value %q is not decimal digits", raw)
		}
	}
	if len(parts) == 2 {
		for _, c := range parts[1] {
			if c != '0' {
				return 0, fmt.Errorf("fee value %q is not an integer minor value", raw)
			}
		}
	}
	v, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || v < 0 || v > MaxFixedMinor {
		return 0, fmt.Errorf("fee value %q is outside 0..99999999999", raw)
	}
	return v, nil
}

// MajorUnits is the exact inverse of MinorUnits: integer minor units ->
// two-decimal text, by integer division/remainder only.
func MajorUnits(minor int64) (string, error) {
	if minor < 0 || minor > MaxFixedMinor {
		return "", fmt.Errorf("minor value %d is outside 0..99999999999", minor)
	}
	return fmt.Sprintf("%d.%02d", minor/100, minor%100), nil
}

// Transform re-encodes every source row's numeric fee_value as integer minor
// units into a BIGINT staging store. Validation is a full first pass; writes
// begin only after every row has passed, so a bad row leaves the staging
// store empty. Staging is required, not optional: the ruled maximum is
// 99,999,999,99 minor units (11 digits), which does not fit numeric(11,2),
// so the minor value cannot be written back into the source column before
// its type changes. Promote copies the staged integers into the real column
// AFTER the generated DDL has made it BIGINT — a bare numeric->bigint cast
// would have rounded, so the exact values must bypass that cast.
func Transform(ctx context.Context, source, staging Store) (int, error) {
	rows, err := source.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("fee transform: read: %w", err)
	}
	type write struct {
		id    string
		minor int64
	}
	plan := make([]write, 0, len(rows))
	for i, row := range rows {
		if !row.FeeValue.Valid {
			return 0, fmt.Errorf("fee transform: row %d (%s): fee_value is NULL", i, row.ID)
		}
		minor, err := MinorUnits(row.FeeValue.String)
		if err != nil {
			return 0, fmt.Errorf("fee transform: row %d (%s): %w", i, row.ID, err)
		}
		if strings.EqualFold(strings.TrimSpace(row.FeeKind), "percent") && minor > MaxPercentMinor {
			return 0, fmt.Errorf("fee transform: row %d (%s): percent fee_value %d exceeds %d", i, row.ID, minor, MaxPercentMinor)
		}
		plan = append(plan, write{id: row.ID, minor: minor})
	}
	for _, w := range plan {
		if err := staging.WriteMinor(ctx, w.id, w.minor); err != nil {
			return 0, fmt.Errorf("fee transform: stage row %s: %w", w.id, err)
		}
	}
	return len(plan), nil
}

// Promote copies the staged integer minor values into the real fee_value
// column after the generated DDL has changed it to BIGINT. Source values
// are integer text, so IntegerUnits (not MinorUnits) parses them; the same
// two-phase validate-then-write discipline applies.
func Promote(ctx context.Context, staging, target Store) (int, error) {
	rows, err := staging.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("fee promote: read staging: %w", err)
	}
	type write struct {
		id    string
		minor int64
	}
	plan := make([]write, 0, len(rows))
	for i, row := range rows {
		if !row.FeeValue.Valid {
			return 0, fmt.Errorf("fee promote: row %d (%s): staged value is NULL", i, row.ID)
		}
		minor, err := IntegerUnits(row.FeeValue.String)
		if err != nil {
			return 0, fmt.Errorf("fee promote: row %d (%s): %w", i, row.ID, err)
		}
		plan = append(plan, write{id: row.ID, minor: minor})
	}
	for _, w := range plan {
		if err := target.WriteMinor(ctx, w.id, w.minor); err != nil {
			return 0, fmt.Errorf("fee promote: write row %s: %w", w.id, err)
		}
	}
	return len(plan), nil
}

// Inverse is the down-path transform: after the generated DDL has returned
// the column to numeric, divide every integer value by 100 to restore the
// two-decimal representation (and the model's '0.00' default semantics).
// Like Transform, it validates the whole pass before issuing any write.
func Inverse(ctx context.Context, source, target Store) (int, error) {
	rows, err := source.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("fee inverse: read: %w", err)
	}
	type write struct {
		id      string
		decimal string
	}
	plan := make([]write, 0, len(rows))
	for i, row := range rows {
		if !row.FeeValue.Valid {
			return 0, fmt.Errorf("fee inverse: row %d (%s): fee_value is NULL", i, row.ID)
		}
		minor, err := IntegerUnits(row.FeeValue.String)
		if err != nil {
			return 0, fmt.Errorf("fee inverse: row %d (%s): %w", i, row.ID, err)
		}
		decimal, err := MajorUnits(minor)
		if err != nil {
			return 0, fmt.Errorf("fee inverse: row %d (%s): %w", i, row.ID, err)
		}
		plan = append(plan, write{id: row.ID, decimal: decimal})
	}
	for _, w := range plan {
		if err := target.WriteDecimal(ctx, w.id, w.decimal); err != nil {
			return 0, fmt.Errorf("fee inverse: write row %s: %w", w.id, err)
		}
	}
	return len(plan), nil
}
