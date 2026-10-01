// Signed denial sink (TKT-150): production forwarding from the
// bookingconfig DenialSink seam (config.go:174-178) to the TKT-126 signed
// sink.
//
// Layering: this adapter lives in audit (infra wiring) and depends on
// the bookingconfig domain contract — never the reverse, so
// bookingconfig stays pure (no DB, no Transit) per doc.go. No import
// cycle: bookingconfig imports authz only.
//
// Cardinality (TKT-143 row D + TKT-152:41, enforced here AND upstream):
//   - 401 NEVER emits (AuthorizeWrite 401 carries no DenialEvent — NT-R7;
//     a 401-flavoured event reaching this adapter is dropped, not logged).
//   - Every 403/422 emits exactly one signed denial (single Log call,
//     outcome=denied, failure_reason=reason code).
//   - Anything else (nil event fields, non-403/422 status) is shed with
//     the shed counter — never logged, never retried.
//
// Signed shape: action preserved (e.g. booking_config.write.denied),
// resource mapped to top-level columns, reason as failure_reason,
// actor as the hashed tenant-local id (ResolveBookingActorID — raw
// sub/kid never logged), metadata EMPTY: config DenialEvents carry no
// allowlisted booking keys (no opaque tid at this seam — the raw Kid
// is tenant scope and stays out of signed metadata per the slug/kid
// rule; role likewise has no allowlisted key). The choice is recorded
// in TKT-150: reconstructibility via actor hash + resource + reason.
//
// Failure discipline: audit errors never alter the authorization
// decision (the caller already denied — deny stays deny) and are never
// retried here (no sync block/retry amplifier). They increment the shed
// counter for operator visibility; ops alert on the metric. This is the
// "limiter/audit error → 429, never fail-open" rule at this seam: the
// request already failed closed, and the shed is counted, not hidden.
package audit

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"

	"github.com/csprng/core/internal/bookingconfig"
)

// compile-time pin: the signed sink satisfies the bookingconfig seam.
var _ bookingconfig.DenialSink = (*SignedDenialSink)(nil)

// SignedDenialSink forwards bookingconfig denial events to a signed
// AuditLogger. Logger is required; Shed counts shed events (a nil Shed
// is replaced with a private counter so sheds are never uncounted).
type SignedDenialSink struct {
	Logger AuditLogger
	Shed   *ShedCounter
}

// shedCounter returns the configured counter or a private fallback.
func (s *SignedDenialSink) counter() *ShedCounter {
	if s != nil && s.Shed != nil {
		return s.Shed
	}
	return &ShedCounter{}
}

// RecordDenial implements bookingconfig.DenialSink. Exactly one signed
// Log call per 403/422 denial; zero calls for anything else.
func (s *SignedDenialSink) RecordDenial(ev bookingconfig.DenialEvent) {
	if s == nil || s.Logger == nil {
		return
	}
	if ev.Status == 401 {
		// 401 never emits (rate-limit log only, per TKT-152:41).
		s.counter().Inc()
		return
	}
	if ev.Status != 403 && ev.Status != 422 {
		s.counter().Inc()
		return
	}
	if ev.Action == "" || ev.ResourceType == "" || ev.ResourceID == "" || ev.Reason == "" {
		s.counter().Inc()
		return
	}
	actorID, err := ResolveBookingActorID(ev.Kid, ev.ActorID)
	if err != nil {
		// Unattributable denial (empty/global-shaped actor): shed, don't
		// emit an unsigned-identity signed record.
		s.counter().Inc()
		return
	}
	err = s.Logger.Log(context.Background(), ev.Action,
		Actor{Type: ActorTypeUser, ID: actorID},
		Resource{Type: ev.ResourceType, ID: ev.ResourceID},
		WithOutcome("denied"), WithFailureReason(ev.Reason))
	if err != nil {
		// Single attempt, no retry: shed with counter. The authorization
		// decision already failed closed upstream; this counts the lost
		// audit for operator follow-up.
		s.counter().Inc()
	}
}

// ShedCounter counts shed (dropped, never retried) denial emissions.
// Cheap and lock-free on the request path (H6 hermetic budget metric).
type ShedCounter struct {
	sheds atomic.Uint64
}

// Inc records one shed event.
func (c *ShedCounter) Inc() {
	if c != nil {
		c.sheds.Add(1)
	}
}

// Count returns the number of shed events observed.
func (c *ShedCounter) Count() uint64 {
	if c == nil {
		return 0
	}
	return c.sheds.Load()
}

// ShedMetricName is the Prometheus counter operators rate() to observe
// denial-audit sheds. The counter is a loss signal, not a volume SLO.
const ShedMetricName = "csprng_booking_audit_denial_shed_total"

// WritePrometheus emits the shed counter in Prometheus text format.
func (c *ShedCounter) WritePrometheus(w io.Writer) error {
	if w == nil {
		return fmt.Errorf("audit: nil metrics writer")
	}
	_, err := fmt.Fprintf(w, "# HELP %s Booking denial-audit events shed without a signed write (single attempt, no retry).\n# TYPE %s counter\n%s %d\n",
		ShedMetricName, ShedMetricName, ShedMetricName, c.Count())
	return err
}
