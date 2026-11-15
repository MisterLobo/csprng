package catalogprovision

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// PolicyRow is one desired-state row of the committed policy artefact
// (the single-file declarative desired-state input; format pinned to
// JSON by this build from the ruled {CSV, YAML, JSON} acceptable set).
type PolicyRow struct {
	PlanKey       string
	UnitAmount    int64
	Currency      string
	Interval      string
	IntervalCount int
}

// policyRowJSON is the closed row schema: exactly these five keys.
// DisallowUnknownFields plus the raw-map exact-set check below close
// the schema against any sixth cell.
type policyRowJSON struct {
	PlanKey       string          `json:"plan_key"`
	UnitAmount    json.RawMessage `json:"unit_amount"`
	Currency      string          `json:"currency"`
	Interval      string          `json:"interval"`
	IntervalCount int             `json:"interval_count"`
}

var reUnitAmount = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

// ParsePolicyArtefact parses the policy artefact fail-closed. ANY
// deviation — bad UTF-8, closed-schema violation, unknown key, unknown
// plan key, non-integer or non-positive amount, wrong interval class,
// interval_count other than 1, non-USD currency, row count other than
// four, duplicate key — returns a class-only error and the caller must
// exit non-zero BEFORE any Stripe call. There is no partial load, no
// skipped-row tolerance, no warn-and-continue.
func ParsePolicyArtefact(data []byte) ([]PolicyRow, error) {
	if !utf8.Valid(data) {
		return nil, failClass(ClassParseUTF8)
	}
	var raw []map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, failClass(ClassParseSchema)
	}
	// Reject trailing garbage after the JSON value.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, failClass(ClassParseSchema)
	}
	if len(raw) != len(orderedPlanKeys()) {
		return nil, failClass(ClassParseRowCount)
	}
	seen := make(map[string]struct{}, len(raw))
	rows := make([]PolicyRow, 0, len(raw))
	for _, r := range raw {
		if len(r) != 5 {
			// Closed schema: exactly the five pinned cells.
			return nil, failClass(ClassParseSchema)
		}
		for k := range r {
			switch k {
			case "plan_key", "unit_amount", "currency", "interval", "interval_count":
			default:
				return nil, failClass(ClassParseSchema)
			}
		}
		// Decode strictly into the typed shape.
		var pj policyRowJSON
		b, err := json.Marshal(r)
		if err != nil {
			return nil, failClass(ClassParseSchema)
		}
		if err := json.Unmarshal(b, &pj); err != nil {
			return nil, failClass(ClassParseSchema)
		}
		key := pj.PlanKey
		if !isClosedEnumKey(key) {
			return nil, failClass(ClassParseKeyUnknown)
		}
		if _, dup := seen[key]; dup {
			return nil, failClass(ClassParseDuplicateKey)
		}
		seen[key] = struct{}{}
		// Unit amount: bare integer minor units — no sign, no fraction,
		// no exponent; strictly positive.
		am := strings.TrimSpace(string(pj.UnitAmount))
		if !reUnitAmount.MatchString(am) {
			return nil, failClass(ClassParseUnitAmount)
		}
		amount, err := strconv.ParseInt(am, 10, 64)
		if err != nil || amount <= 0 {
			return nil, failClass(ClassParseUnitAmount)
		}
		if pj.Currency != "usd" {
			return nil, failClass(ClassParseCurrency)
		}
		if pj.Interval != "month" && pj.Interval != "year" {
			return nil, failClass(ClassParseInterval)
		}
		if pj.IntervalCount != 1 {
			return nil, failClass(ClassParseIntervalCnt)
		}
		// Byte-equality of metadata.plan_key with the row key is
		// structural: the row key IS the value the Price will carry.
		rows = append(rows, PolicyRow{
			PlanKey:       key,
			UnitAmount:    amount,
			Currency:      pj.Currency,
			Interval:      pj.Interval,
			IntervalCount: pj.IntervalCount,
		})
	}
	// Pinned order: the four keys in planKeyOrder.
	ordered := make([]PolicyRow, 0, len(rows))
	for _, key := range orderedPlanKeys() {
		for _, r := range rows {
			if r.PlanKey == key {
				ordered = append(ordered, r)
			}
		}
	}
	return ordered, nil
}
