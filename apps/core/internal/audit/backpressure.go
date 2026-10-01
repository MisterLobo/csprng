// Backpressure budget pins (TKT-150 H6).
//
// Architecture (fixed here; numbers stay verify-tagged):
//   - Booking §2.3 transitions + row-F failures + every 403/422 denial
//     are REQUIRED outcomes on the reserved unsampled path: sampling
//     them would break lifecycle reconstructibility (the ticket Goal).
//     They are emitted synchronously through AuditLogger.Log, whose
//     transactional outbox write (audit_log_outbox, TKT-126) IS the async
//     decoupling — the relay drains the outbox, never the request path.
//   - 429-volume (scraping/limiter hits) is sampled/aggregated UPSTREAM
//     at the query-hit layer (availability.AsyncAuditSink). Observed
//     in-repo wiring (server/availability_wiring.go, query.go) uses
//     queue 256 / sample 1:100 — cited as the query-hit precedent, NOT
//     adopted as booking pins.
//   - Limiter/audit error → 429, never fail-open: the authorization
//     decision already failed closed; audit loss is shed-with-counter
//     (ShedCounter), never retried, never promoted to allow.
//
// Production N/window/metric + queue-bound pins require product +
// security sign-off and are verify-tagged follow-ups in TKT-150 (the
// stealth-decision rule forbids inventing them here). AsyncBudget below
// is the mechanism that will carry those pins: explicit constructor
// params, no defaults, validation hermetically tested.
package audit

import (
	"fmt"
	"time"
)

// Booking audit outcome classes.
const (
	// OutcomeClassRequired: unsampled reserved path (transitions,
	// row-F failures, 403/422 denials).
	OutcomeClassRequired = "required"
	// OutcomeClassSampledUpstream: 429-volume, sampled/aggregated at the
	// query-hit layer before it ever reaches booking emitters.
	OutcomeClassSampledUpstream = "sampled-upstream"
)

// ClassifyBookingOutcome maps an audit outcome to its backpressure class.
// Transition successes, payment failures, and authZ denials/rejections
// are required (unsampled); rate-limit volume is sampled upstream.
// Unknown outcomes fail closed to required (dropping an unclassified
// security event by sampling would lose it silently).
func ClassifyBookingOutcome(outcome string) string {
	if outcome == "allowed" || outcome == "sampled" || outcome == "rate_limited" {
		return OutcomeClassSampledUpstream
	}
	return OutcomeClassRequired
}

// AsyncBudget carries the async outbox/queue pins for a future worker
// draining booking audit events. All fields are explicit constructor
// params — there are no defaults because production N/window/bounds are
// verify-tagged follow-ups (product + security), not values this slice
// may invent.
type AsyncBudget struct {
	// RequiredQueueBound caps the reserved queue (403/422 + transitions).
	RequiredQueueBound int
	// AllowedQueueBound caps the sampled queue (429-volume).
	AllowedQueueBound int
	// SampleEvery keeps 1 in N allowed-hit events (1 = keep all).
	SampleEvery uint64
	// Window is the aggregation window for sampled volume.
	Window time.Duration
}

// NewAsyncBudget validates an explicit budget pin. Bounds must be ≥1
// (a zero bound is a silent drop-all); SampleEvery ≥1; Window > 0.
func NewAsyncBudget(requiredBound, allowedBound int, sampleEvery uint64, window time.Duration) (AsyncBudget, error) {
	if requiredBound < 1 {
		return AsyncBudget{}, fmt.Errorf("audit: required queue bound must be ≥1 (got %d)", requiredBound)
	}
	if allowedBound < 1 {
		return AsyncBudget{}, fmt.Errorf("audit: allowed queue bound must be ≥1 (got %d)", allowedBound)
	}
	if sampleEvery < 1 {
		return AsyncBudget{}, fmt.Errorf("audit: sampleEvery must be ≥1 (got %d)", sampleEvery)
	}
	if window <= 0 {
		return AsyncBudget{}, fmt.Errorf("audit: aggregation window must be > 0")
	}
	return AsyncBudget{
		RequiredQueueBound: requiredBound,
		AllowedQueueBound:  allowedBound,
		SampleEvery:        sampleEvery,
		Window:             window,
	}, nil
}
