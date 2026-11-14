// TKT-316m — test-observability seam for option capture (QA-stage
// review, E-1/A-2).
//
// `Option` is `func(*logOptions)` with an UNEXPORTED parameter, so a test
// double in a sibling package (e.g. internal/journey) cannot apply the
// options a Log call carried. This file resolves the applied set into an
// exported, read-only view so cross-package test doubles can assert the
// minted row's stage / metadata / outbox-payload fields.
//
// Internal module seam only. Never called by production paths. Not a wire
// surface, not an RPC, not a message, not an audit class, not a member of
// any closed vocabulary. It injects no defaults and performs no merges —
// it reports exactly what the option functions recorded.
package audit

// CapturedOptions is the exported, read-only view of the option set
// applied at a Log call. Absent options report their zero values.
type CapturedOptions struct {
	Stage         string
	Outcome       string
	Metadata      map[string]interface{}
	OutboxFields  map[string]interface{}
	FailureReason string
}

// CaptureOptions applies opts against a fresh logOptions and returns the
// exported view. Test doubles in sibling packages use it to observe what
// a Log call carried; production code never calls it.
func CaptureOptions(opts ...Option) CapturedOptions {
	var o logOptions
	for _, opt := range opts {
		opt(&o)
	}
	return CapturedOptions{
		Stage:         captureString(o.stage),
		Outcome:       captureString(o.outcome),
		Metadata:      o.metadata,
		OutboxFields:  o.outboxFields,
		FailureReason: captureString(o.failureReason),
	}
}

func captureString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
