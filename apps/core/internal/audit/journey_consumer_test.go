// TKT-316m — the ADR-041d D4 idempotent consumer, the tenant-bound socket
// seam, and the tuple/class-mask gates. Hermetic throughout: in-memory
// dedup backed by the captured marker rows (mirroring the pinned
// read-through), a capturing marker logger, and the in-memory
// TenantBoundSocketHub.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// captureJourneyMarker is a capturing AuditLogger mirroring the plan-confirm
// capture fake one lane over; it applies options against the package's
// logOptions so the exact minted metadata is visible to assertions.
type captureJourneyMarker struct {
	rows    []capturedJourneyRow
	failLog error
}

type capturedJourneyRow struct {
	action   string
	outcome  string
	stage    string
	md       map[string]interface{}
	resource Resource
	actor    Actor
}

func (c *captureJourneyMarker) Log(_ context.Context, action string, actor Actor, resource Resource, opts ...Option) error {
	if c.failLog != nil {
		return c.failLog
	}
	var o logOptions
	for _, opt := range opts {
		opt(&o)
	}
	c.rows = append(c.rows, capturedJourneyRow{
		action:   action,
		outcome:  derefStr(o.outcome),
		stage:    derefStr(o.stage),
		md:       o.metadata,
		resource: resource,
		actor:    actor,
	})
	return nil
}

func (c *captureJourneyMarker) Verify(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// memoJourneyDedup consults the captured marker rows exactly as the pinned
// read-through consults public.platform_audit_log: action = marker token,
// metadata->>'event_id' = the envelope's event_id. Existence only.
type memoJourneyDedup struct{ marker *captureJourneyMarker }

func (m memoJourneyDedup) JourneyEventApplied(_ context.Context, eventID string) (bool, error) {
	for _, r := range m.marker.rows {
		if r.action != JourneyStepCompletedAnnounceAction {
			continue
		}
		if got, _ := r.md["event_id"].(string); got == eventID {
			return true, nil
		}
	}
	return false, nil
}

// captureAnnouncer records deliveries per tenant.
type captureAnnouncer struct {
	delivered map[string][]JourneyStepCompleted
	fail      error
}

func newCaptureAnnouncer() *captureAnnouncer {
	return &captureAnnouncer{delivered: map[string][]JourneyStepCompleted{}}
}

func (a *captureAnnouncer) AnnounceJourneyStepCompleted(_ context.Context, tenantID string, event JourneyStepCompleted) error {
	if a.fail != nil {
		return a.fail
	}
	a.delivered[tenantID] = append(a.delivered[tenantID], event)
	return nil
}

// journeyTestPayload builds the exact envelope the relay publishes for an
// emitter-minted row (insertRecord shape).
func journeyTestPayload(t *testing.T, slug, tenantID, fromStage, toStage, eventID string) []byte {
	t.Helper()
	md, err := json.Marshal(map[string]interface{}{
		"slug":      slug,
		"tenant_id": tenantID,
		"event_id":  eventID,
	})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]interface{}{
		"id":            "00000000-0000-0000-0000-0000000000aa",
		"occurred_at":   time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
		"version":       "1",
		"action":        journeyStepCompletedActionByToStage[toStage],
		"actor_type":    "system",
		"resource_type": "tenant",
		"resource_id":   tenantID,
		"outcome":       "success",
		"stage":         toStage,
		"from_stage":    fromStage,
		"to_stage":      toStage,
		"metadata":      json.RawMessage(md),
		"signature":     "sig",
		"signer_kid":    "kid",
	})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

const (
	testEventID     = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testEventID2    = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	testSlug        = "acme"
	testTenantID    = "7d3b0f6e-2c6b-4c9a-9d2a-1c0f2d3a4b5c"
	testOtherTenant = "9c4c1a7f-3d7c-4d0b-8e3b-2d1e0c4a5b6d"
)

func TestJourneyConsumerAppliesOncePerEvent(t *testing.T) {
	t.Run("journey-step-completed-emitted-once-per-transition", func(t *testing.T) {
		marker := &captureJourneyMarker{}
		announcer := newCaptureAnnouncer()
		c := &JourneyConsumer{Dedup: memoJourneyDedup{marker}, Marker: marker, Announcer: announcer}
		payload := journeyTestPayload(t, testSlug, testTenantID, "wizard_in_progress", "provisioning", testEventID)

		if err := c.ConsumePayload(context.Background(), payload); err != nil {
			t.Fatalf("first consume: %v", err)
		}
		if got := len(announcer.delivered[testTenantID]); got != 1 {
			t.Fatalf("announced %d times on first delivery, want 1", got)
		}
		if len(marker.rows) != 1 {
			t.Fatalf("marker rows = %d, want 1", len(marker.rows))
		}
		if err := ValidateJourneyEventRow(marker.rows[0].action, marker.rows[0].md); err != nil {
			t.Fatalf("marker row fails tuple/class conformance: %v", err)
		}
		if err := c.ConsumePayload(context.Background(), payload); err != nil {
			t.Fatalf("replay consume must be a no-op, got: %v", err)
		}
		if got := len(announcer.delivered[testTenantID]); got != 1 {
			t.Fatalf("replay re-announced: %d deliveries, want 1", got)
		}
		if len(marker.rows) != 1 {
			t.Fatalf("replay minted a second marker row: %d, want 1", len(marker.rows))
		}
	})
}

func TestConsumerIdempotentReplay(t *testing.T) {
	t.Run("journey-step-completed-emitted-once-per-transition", func(t *testing.T) {
		// ADR-041d Enforcement pin (details 8): replay of the same envelope
		// results in no additional row; forwarding row-count stable. The
		// pin platform_audit_log.metadata->>'event_id' is the source of
		// truth (mirrored here by the memo read-through).
		marker := &captureJourneyMarker{}
		announcer := newCaptureAnnouncer()
		c := &JourneyConsumer{Dedup: memoJourneyDedup{marker}, Marker: marker, Announcer: announcer}
		payloads := [][]byte{
			journeyTestPayload(t, testSlug, testTenantID, "wizard_in_progress", "provisioning", testEventID),
			journeyTestPayload(t, testSlug, testTenantID, "wizard_in_progress", "provisioning", testEventID),
			journeyTestPayload(t, testSlug, testTenantID, "wizard_in_progress", "provisioning", testEventID),
		}
		for i, payload := range payloads {
			if err := c.ConsumePayload(context.Background(), payload); err != nil {
				t.Fatalf("consume #%d: %v", i, err)
			}
		}
		if got := len(announcer.delivered[testTenantID]); got != 1 {
			t.Fatalf("applied %d times across 3 deliveries of the same event_id, want 1", got)
		}
		if len(marker.rows) != 1 {
			t.Fatalf("marker rows = %d across 3 deliveries, want exactly 1 (forwarding row-count stable)", len(marker.rows))
		}
	})
}

func TestJourneyConsumerRefusesMalformedEnvelope(t *testing.T) {
	marker := &captureJourneyMarker{}
	announcer := newCaptureAnnouncer()
	c := &JourneyConsumer{Dedup: memoJourneyDedup{marker}, Marker: marker, Announcer: announcer}

	bad := []struct {
		name    string
		payload []byte
	}{
		{"not json", []byte("{")},
		{"missing event_id", []byte(`{"action":"tenant.provisioning_started","stage":"provisioning","occurred_at":"2026-11-15T12:00:00Z","metadata":{"slug":"acme","tenant_id":"t-1"},"from_stage":"wizard_in_progress","to_stage":"provisioning"}`)},
		{"event_id not hex", journeyTestPayload(t, testSlug, testTenantID, "wizard_in_progress", "provisioning", "zzzz")},
		{"missing tenant_id", []byte(`{"action":"tenant.provisioning_started","stage":"provisioning","occurred_at":"2026-11-15T12:00:00Z","metadata":{"slug":"acme","event_id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},"from_stage":"wizard_in_progress","to_stage":"provisioning"}`)},
		{"missing slug", []byte(`{"action":"tenant.provisioning_started","stage":"provisioning","occurred_at":"2026-11-15T12:00:00Z","metadata":{"tenant_id":"t-1","event_id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},"from_stage":"wizard_in_progress","to_stage":"provisioning"}`)},
		{"bad occurred_at", []byte(`{"action":"tenant.provisioning_started","stage":"provisioning","occurred_at":"not-a-time","metadata":{"slug":"acme","tenant_id":"t-1","event_id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},"from_stage":"wizard_in_progress","to_stage":"provisioning"}`)},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if err := c.ConsumePayload(context.Background(), tc.payload); err == nil {
				t.Fatal("malformed envelope must be refused")
			}
			if len(marker.rows) != 0 || len(announcer.delivered) != 0 {
				t.Fatal("refused envelope must not be applied or marked")
			}
		})
	}
}

func TestJourneyConsumerUnwiredRefuses(t *testing.T) {
	payload := journeyTestPayload(t, testSlug, testTenantID, "wizard_in_progress", "provisioning", testEventID)
	c := &JourneyConsumer{}
	if err := c.ConsumePayload(context.Background(), payload); err == nil {
		t.Fatal("unwired consumer must refuse, never apply blind")
	}
}

func TestJourneyConsumerMarkerFailureRedeliversThenDedups(t *testing.T) {
	marker := &captureJourneyMarker{failLog: fmt.Errorf("boom")}
	announcer := newCaptureAnnouncer()
	c := &JourneyConsumer{Dedup: memoJourneyDedup{marker}, Marker: marker, Announcer: announcer}
	payload := journeyTestPayload(t, testSlug, testTenantID, "wizard_in_progress", "provisioning", testEventID)

	if err := c.ConsumePayload(context.Background(), payload); err == nil {
		t.Fatal("marker write failure must surface")
	}
	if got := len(announcer.delivered[testTenantID]); got != 1 {
		t.Fatalf("announce deliveries = %d, want 1 (announce precedes marker for at-least-once)", got)
	}

	marker.failLog = nil
	if err := c.ConsumePayload(context.Background(), payload); err != nil {
		t.Fatalf("redelivery after marker failure: %v", err)
	}
	if got := len(announcer.delivered[testTenantID]); got != 2 {
		t.Fatalf("redelivery re-announced %d times total, want 2 (at-least-once)", got)
	}
	if len(marker.rows) != 1 {
		t.Fatalf("marker rows = %d, want 1", len(marker.rows))
	}

	if err := c.ConsumePayload(context.Background(), payload); err != nil {
		t.Fatalf("post-marker replay must be a no-op: %v", err)
	}
	if got := len(announcer.delivered[testTenantID]); got != 2 {
		t.Fatalf("post-marker replay re-announced: %d, want 2", got)
	}
}

func TestSocketTenantBoundRefusesCrossTenant(t *testing.T) {
	t.Run("socket-tenant-bound-refuses-cross-tenant", func(t *testing.T) {
		hub := NewTenantBoundSocketHub()
		sockA, err := hub.Register(testTenantID)
		if err != nil {
			t.Fatal(err)
		}
		sockB, err := hub.Register(testOtherTenant)
		if err != nil {
			t.Fatal(err)
		}
		// Anonymous/unbound sockets are refused outright.
		if _, err := hub.Register(""); err == nil {
			t.Fatal("anonymous socket registration must be refused")
		}
		if _, err := hub.Register("   "); err == nil {
			t.Fatal("whitespace tenant binding must be refused")
		}
		ctx := context.Background()
		ev := JourneyStepCompleted{Slug: testSlug, FromStage: "wizard_in_progress", ToStage: "provisioning", EventID: testEventID, EmittedAt: time.Now()}
		if err := hub.AnnounceJourneyStepCompleted(ctx, testTenantID, ev); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-sockA.C():
			if got.Slug != testSlug || got.ToStage != "provisioning" || got.EventID != testEventID {
				t.Fatalf("socket A received %+v", got)
			}
		default:
			t.Fatal("tenant-A socket did not receive its own tenant's event")
		}
		select {
		case got := <-sockB.C():
			t.Fatalf("tenant-B socket observed tenant-A's event: %+v", got)
		default:
		}
		// An unbound announce is refused; a tenant with zero bound sockets
		// is a silent no-op — never a broadcast.
		if err := hub.AnnounceJourneyStepCompleted(ctx, "", ev); err == nil {
			t.Fatal("unbound announce must be refused")
		}
		if err := hub.AnnounceJourneyStepCompleted(ctx, "00000000-0000-0000-0000-0000000000ff", ev); err != nil {
			t.Fatalf("zero bound sockets must be a silent no-op, got: %v", err)
		}
		// Closing the socket unbinds it: no further deliveries.
		hub.Close(sockA)
		if err := hub.AnnounceJourneyStepCompleted(ctx, testTenantID, ev); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-sockA.C():
			t.Fatalf("closed socket observed %+v", got)
		default:
		}
	})
}

func TestAuditTupleConformanceJourneyEvents(t *testing.T) {
	t.Run("audit-tuple-conformance-journey-events", func(t *testing.T) {
		// Every token this build may write is an existing HEAD registry
		// token; the zero-net-new-class discipline holds by construction.
		for _, action := range JourneyStepCompletedRegistryActions() {
			if !IsJourneyStepCompletedRegistryAction(action) {
				t.Fatalf("registry enumeration contains a token the predicate rejects: %q", action)
			}
		}

		// Every to_stage the six emit sites can produce maps onto the
		// registry; universal-only names never mint a carrier row.
		for toStage := range journeyStepCompletedActionByToStage {
			action, ok := JourneyStepCompletedActionForToStage(toStage)
			if !ok {
				t.Fatalf("emittable to_stage %q has no registry token — the mapping must be total over emittable stages", toStage)
			}
			if !IsJourneyStepCompletedRegistryAction(action) {
				t.Fatalf("mapping to_stage %q -> %q which is not an existing HEAD registry token", toStage, action)
			}
		}

		valid := map[string]interface{}{
			"slug": testSlug, "tenant_id": testTenantID, "event_id": testEventID,
		}
		validWithRequestID := map[string]interface{}{
			"slug": testSlug, "tenant_id": testTenantID, "event_id": testEventID, "request_id": "req-123",
		}
		for _, action := range JourneyStepCompletedRegistryActions() {
			if err := ValidateJourneyEventRow(action, valid); err != nil {
				t.Errorf("well-formed minted row for action %q fails conformance: %v", action, err)
			}
			if err := ValidateJourneyEventRow(action, validWithRequestID); err != nil {
				t.Errorf("well-formed minted row (with request_id) for action %q fails conformance: %v", action, err)
			}
		}

		// The ceiling is a ceiling: anything beyond (slug, tenant_id,
		// request_id?, event_id) is refused — no policy_version, no
		// verdict_classes, no identity-class member, no verdict key, no PII.
		extra := []string{"policy_version", "verdict_classes", "verdict", "identity_class", "founder", "email", "name", "amount", "token"}
		for _, k := range extra {
			md := map[string]interface{}{"slug": testSlug, "tenant_id": testTenantID, "event_id": testEventID, k: "x"}
			if err := ValidateJourneyEventRow("tenant.provisioning_started", md); err == nil {
				t.Errorf("metadata key %q must be refused — outside the ceiling", k)
			}
		}
		// No new class: journey.step_completed-class tokens and HEAD-free
		// tokens are refused.
		for _, action := range []string{"tenant.journey.step_completed", "journey.step_completed", "tenant.created", "tenant.journey.provisioning_completed", ""} {
			if err := ValidateJourneyEventRow(action, valid); err == nil {
				t.Errorf("action %q must be refused — not a pinned existing registry token for this build", action)
			}
		}
		// event_id must be the opaque hash shape.
		for _, bad := range []string{"", "xyz", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcde"} {
			md := map[string]interface{}{"slug": testSlug, "tenant_id": testTenantID, "event_id": bad}
			if err := ValidateJourneyEventRow("tenant.provisioning_started", md); err == nil {
				t.Errorf("event_id %q must be refused", bad)
			}
		}
		// slug/tenant_id are mandatory on every minted row.
		missing := []map[string]interface{}{
			{"tenant_id": testTenantID, "event_id": testEventID},
			{"slug": testSlug, "event_id": testEventID},
		}
		for _, md := range missing {
			if err := ValidateJourneyEventRow("tenant.updated", md); err == nil {
				t.Errorf("incomplete minted row must be refused: %v", md)
			}
		}
	})
}

func TestJourneyStepCompletedActionForToStageFailsClosed(t *testing.T) {
	for _, unmapped := range []string{"pending", "wizard_in_progress", "deleted", "bogus", ""} {
		if action, ok := JourneyStepCompletedActionForToStage(unmapped); ok {
			t.Errorf("to_stage %q mapped to %q — want fail-closed (no carrier row)", unmapped, action)
		}
	}
	for _, mapped := range []string{
		"provisioning", "provisioning_failed", "complete", "suspended", "abandoned",
		"pending_accept", "waiting_for_payment", "payment_failed", "past_due",
	} {
		if _, ok := JourneyStepCompletedActionForToStage(mapped); !ok {
			t.Errorf("emittable to_stage %q must map", mapped)
		}
	}
}
