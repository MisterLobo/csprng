// Signed denial sink tests (TKT-150): forwarding cardinality, 401
// exclusion, shed-with-counter, and the end-to-end proof that a live
// bookingconfig AuthorizeWrite denial lands as exactly one signed
// audit record. Hermetic throughout (fakeTransitSigner + auditfake).
package audit

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/bookingconfig"
)

// failingLogger is an AuditLogger whose Log always fails (proves the
// shed-with-counter discipline without infrastructure).
type failingLogger struct{}

func (failingLogger) Log(_ context.Context, _ string, _ Actor, _ Resource, _ ...Option) error {
	return errTestLoggerDown
}

func (failingLogger) Verify(_ context.Context, _ uuid.UUID) (bool, error) {
	return false, errTestLoggerDown
}

type testLoggerErr string

func (e testLoggerErr) Error() string { return string(e) }

const errTestLoggerDown = testLoggerErr("audit: test logger down")

func newSignedSink(t *testing.T) (*SignedDenialSink, *fakeAuditState, *fakeTransitSigner, *ShedCounter) {
	t.Helper()
	logger, st, tr := newEmitterTestLogger(t)
	shed := &ShedCounter{}
	return &SignedDenialSink{Logger: logger, Shed: shed}, st, tr, shed
}

func configDenial(status int, reason string) bookingconfig.DenialEvent {
	return bookingconfig.DenialEvent{
		Action:       "booking_config.write.denied",
		ActorID:      "u_p1",
		Role:         "provider",
		ResourceType: "booking_config.timeouts",
		ResourceID:   "provider_settings/P1",
		Reason:       reason,
		Status:       status,
		Kid:          emitterTestKid,
	}
}

// --- Cardinality: every 403/422 exactly one signed denial ---

func TestSignedDenialSink_Forwards403(t *testing.T) {
	sink, st, tr, shed := newSignedSink(t)
	sink.RecordDenial(configDenial(403, "not-owning-party"))
	if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
		t.Fatalf("403 must emit exactly once: sign/audit/outbox = %d/%d/%d", s, a, o)
	}
	if shed.Count() != 0 {
		t.Fatalf("shed = %d, want 0 on success", shed.Count())
	}
	id, err := uuid.Parse(onlyRecordID(t, st))
	if err != nil {
		t.Fatalf("parse stored id: %v", err)
	}
	st.mu.Lock()
	var stored *fakeAuditRow
	for _, row := range st.records {
		stored = row
	}
	gotOutcome, _ := stored.cols[colOutcome].(string)
	gotReason, _ := stored.cols[colFailureReason].(string)
	gotAction, _ := stored.cols[colAction].(string)
	gotResType, _ := stored.cols[colResourceType].(string)
	gotActor, _ := stored.cols[colActorID].(string)
	gotMeta, _ := stored.cols[colMetadata].([]byte)
	st.mu.Unlock()
	if gotOutcome != "denied" || gotReason != "not-owning-party" {
		t.Errorf("outcome/reason = %q/%q, want denied/not-owning-party", gotOutcome, gotReason)
	}
	if gotAction != "booking_config.write.denied" || gotResType != "booking_config.timeouts" {
		t.Errorf("action/resource = %q/%q, want preserved config values", gotAction, gotResType)
	}
	wantActor, err := ResolveBookingActorID(emitterTestKid, "u_p1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if gotActor != wantActor {
		t.Errorf("actor = %q, want hashed tenant-local id (raw sub never logged)", gotActor)
	}
	if string(gotMeta) != "{}" {
		t.Errorf("denial metadata = %s, want {} (raw kid/role stay out of signed metadata)", gotMeta)
	}
	logger := sink.Logger.(*SQLAuditLogger)
	if valid, err := logger.Verify(context.Background(), id); err != nil || !valid {
		t.Fatalf("Verify = %v, %v; want true, nil", valid, err)
	}
}

func TestSignedDenialSink_Forwards422(t *testing.T) {
	sink, st, tr, _ := newSignedSink(t)
	sink.RecordDenial(configDenial(422, "privileged-key"))
	if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
		t.Fatalf("422 must emit exactly once: %d/%d/%d", s, a, o)
	}
}

// --- 401 never emits; non-deniable statuses shed ---

func TestSignedDenialSink_Drops401(t *testing.T) {
	sink, st, tr, shed := newSignedSink(t)
	sink.RecordDenial(configDenial(401, "unauthenticated"))
	if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
		t.Fatalf("401 must never emit: %d/%d/%d", s, a, o)
	}
	if shed.Count() != 1 {
		t.Fatalf("shed = %d, want 1 (dropped 401 is counted, not hidden)", shed.Count())
	}
}

func TestSignedDenialSink_DropsNonDenialStatus(t *testing.T) {
	for _, status := range []int{200, 429, 500} {
		t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
			sink, st, tr, shed := newSignedSink(t)
			sink.RecordDenial(configDenial(status, "not-owning-party"))
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("status %d must not emit: %d/%d/%d", status, s, a, o)
			}
			if shed.Count() != 1 {
				t.Fatalf("status %d: shed = %d, want 1", status, shed.Count())
			}
		})
	}
}

func TestSignedDenialSink_DropsUnattributable(t *testing.T) {
	// Empty actor (unauthenticated-shaped) and global-shaped actors are
	// shed, never emitted as signed records.
	for name, actor := range map[string]string{
		"empty": "",
		"email": "holder@example.com",
		"uuid":  "123e4567-e89b-12d3-a456-426614174000",
	} {
		t.Run(name, func(t *testing.T) {
			sink, st, tr, shed := newSignedSink(t)
			ev := configDenial(403, "role-denied")
			ev.ActorID = actor
			sink.RecordDenial(ev)
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("unattributable denial must not emit: %d/%d/%d", s, a, o)
			}
			if shed.Count() != 1 {
				t.Fatalf("shed = %d, want 1", shed.Count())
			}
		})
	}
}

func TestSignedDenialSink_NilSafe(t *testing.T) {
	var nilSink *SignedDenialSink
	nilSink.RecordDenial(configDenial(403, "role-denied")) // must not panic
	(&SignedDenialSink{}).RecordDenial(configDenial(403, "role-denied"))
	(&SignedDenialSink{Shed: &ShedCounter{}}).RecordDenial(configDenial(403, "role-denied"))
}

// --- Shed on logger failure: single attempt, no retry, counted ---

func TestSignedDenialSink_ShedsOnLoggerError(t *testing.T) {
	shed := &ShedCounter{}
	sink := &SignedDenialSink{Logger: failingLogger{}, Shed: shed}
	sink.RecordDenial(configDenial(403, "role-denied"))
	if shed.Count() != 1 {
		t.Fatalf("shed = %d, want 1 (one attempt, no retry, counted)", shed.Count())
	}
}

// --- Shed metric exposition (H6 hermetic budget metric) ---

func TestShedCounter_Metric(t *testing.T) {
	var nilCounter *ShedCounter
	if nilCounter.Count() != 0 {
		t.Fatal("nil counter must read 0")
	}
	nilCounter.Inc() // must not panic
	c := &ShedCounter{}
	c.Inc()
	c.Inc()
	if c.Count() != 2 {
		t.Fatalf("count = %d, want 2", c.Count())
	}
	var sb strings.Builder
	if err := c.WritePrometheus(&sb); err != nil {
		t.Fatalf("WritePrometheus: %v", err)
	}
	out := sb.String()
	if !strings.Contains(out, ShedMetricName) || !strings.Contains(out, " 2\n") {
		t.Errorf("metric exposition missing name/count:\n%s", out)
	}
	if err := c.WritePrometheus(nil); err == nil {
		t.Error("nil writer must error")
	}
}

// --- End-to-end: live AuthorizeWrite denial → exactly one signed record ---

func TestSignedDenialSink_AuthorizeWriteWiring(t *testing.T) {
	// Cross-tenant write (NT-R5 shape): the enforcer denies 403 with a
	// DenialEvent; the signed sink lands it as one signed audit record.
	// This wires what EXISTS (denial path); transition call sites await
	// TKT-188.
	caller := bookingconfig.Caller{Authenticated: true, Role: bookingconfig.RoleOrgAdmin, UserID: "u_admin_a", OrgID: "org_a", Kid: "kid-a"}
	target := bookingconfig.Target{Kid: "kid-b", OrgID: "org_a", ResourceID: "org_booking_policies/org_a"}
	d := bookingconfig.AuthorizeWrite(caller, target, bookingconfig.SurfaceRefundFlags)
	if d.Allow || d.Status != 403 || d.Denial == nil {
		t.Fatalf("want 403 + DenialEvent, got allow=%v status=%d denial=%v", d.Allow, d.Status, d.Denial != nil)
	}
	sink, st, tr, _ := newSignedSink(t)
	sink.RecordDenial(*d.Denial)
	if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
		t.Fatalf("enforcer denial must land exactly once signed: %d/%d/%d", s, a, o)
	}

	// 401 path: unauthenticated carries NO DenialEvent — nothing to
	// forward, nothing emitted (NT-R7).
	anon := bookingconfig.Caller{Authenticated: false}
	d401 := bookingconfig.AuthorizeWrite(anon, target, bookingconfig.SurfaceBlocks)
	if d401.Status != 401 || d401.Denial != nil {
		t.Fatalf("401 must carry no DenialEvent, got status=%d denial=%v", d401.Status, d401.Denial != nil)
	}
}

// --- H6 classification: required unsampled vs 429 sampled-upstream ---

func TestClassifyBookingOutcome(t *testing.T) {
	for _, outcome := range []string{"success", "failed", "denied", "rejected", "weird-future-outcome"} {
		if got := ClassifyBookingOutcome(outcome); got != OutcomeClassRequired {
			t.Errorf("outcome %q class = %q, want required (fail-closed to unsampled)", outcome, got)
		}
	}
	for _, outcome := range []string{"allowed", "sampled", "rate_limited"} {
		if got := ClassifyBookingOutcome(outcome); got != OutcomeClassSampledUpstream {
			t.Errorf("outcome %q class = %q, want sampled-upstream", outcome, got)
		}
	}
}

func TestNewAsyncBudget_Validation(t *testing.T) {
	if _, err := NewAsyncBudget(64, 32, 10, time.Minute); err != nil {
		t.Fatalf("explicit budget rejected: %v", err)
	}
	for name, args := range map[string][3]int{
		"zero required bound": {0, 32, 10},
		"zero allowed bound":  {64, 0, 10},
		"zero sample":         {64, 32, 0},
	} {
		if _, err := NewAsyncBudget(args[0], args[1], uint64(args[2]), time.Minute); err == nil {
			t.Errorf("%s must be rejected (a zero is a silent drop-all)", name)
		}
	}
	if _, err := NewAsyncBudget(64, 32, 10, 0); err == nil {
		t.Error("zero window must be rejected")
	}
}
