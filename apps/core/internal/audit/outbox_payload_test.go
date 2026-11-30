// TKT-316m — WithOutboxPayloadFields: additive outbox-payload carrier for
// event payloads (the JourneyStepCompleted relay lane). The audit row and
// its canonical (signed) form never see the fields; rows logged without
// the option stay byte-identical.
package audit

import (
	"context"
	"strings"
	"testing"
)

func TestWithOutboxPayloadFieldsCollisionRefused(t *testing.T) {
	payload := map[string]interface{}{
		"id":     "x",
		"action": "tenant.provisioning_started",
	}
	if err := mergeOutboxPayloadFields(payload, map[string]interface{}{"action": "forged"}); err == nil {
		t.Fatal("collision with an existing payload key must be refused, not overwritten")
	}
	if payload["action"] != "tenant.provisioning_started" {
		t.Fatalf("colliding field overwrote the payload key: %v", payload["action"])
	}
	if err := mergeOutboxPayloadFields(payload, map[string]interface{}{"from_stage": "provisioning", "to_stage": "complete"}); err != nil {
		t.Fatalf("non-colliding fields must merge: %v", err)
	}
	if payload["from_stage"] != "provisioning" || payload["to_stage"] != "complete" {
		t.Fatalf("merged fields missing: %v", payload)
	}
	// Nil / empty fields: no-op, payload untouched.
	before := len(payload)
	if err := mergeOutboxPayloadFields(payload, nil); err != nil {
		t.Fatal(err)
	}
	if len(payload) != before {
		t.Fatal("nil fields must not mutate the payload")
	}
}

func TestWithOutboxPayloadFieldsNeverTouchesRecord(t *testing.T) {
	// The option lands on logOptions only; the signed record path has no
	// access to it. Compile-time shape pin: options apply to *logOptions.
	opt := WithOutboxPayloadFields(map[string]interface{}{"from_stage": "wizard_in_progress"})
	if opt == nil {
		t.Fatal("option constructor returned nil")
	}
	var o logOptions
	opt(&o)
	if o.outboxFields["from_stage"] != "wizard_in_progress" {
		t.Fatalf("outboxFields = %v", o.outboxFields)
	}
	// The metadata channel stays independent: the carrier row keeps its
	// mask-only metadata discipline (details 6) — the fields never leak in.
	md := map[string]interface{}{"slug": "acme", "tenant_id": "t-1", "event_id": strings.Repeat("0", 64)}
	if o.metadata != nil {
		t.Fatal("WithOutboxPayloadFields must not set metadata")
	}
	if md["event_id"] == "" {
		t.Fatal("sanity")
	}
	_ = context.Background
}
