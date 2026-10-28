package audit

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// TestEmitBookingRead covers the TKT-051f audit-layer emitter for booking.read.
// It drives the REAL audit.EmitBookingRead behind the fakeTransitSigner +
// auditfake seams (the same pattern as TestEmitBookingTransition_Matrix and
// the denial sink tests), so a passing case proves an actual signed row lands
// (sign + audit insert + outbox insert) and a refused case writes nothing.
func TestEmitBookingRead(t *testing.T) {
	ctx := context.Background()
	const resourceID = "bk-read-001"

	t.Run("emits exactly one signed record with derived actor and resource", func(t *testing.T) {
		logger, st, tr := newEmitterTestLogger(t)
		params := ReadAuditParams{
			Action:     ActionBookingRead,
			Kid:        emitterTestKid,
			Sub:        emitterTestSub,
			ResourceID: resourceID,
		}
		if err := EmitBookingRead(ctx, logger, params); err != nil {
			t.Fatalf("EmitBookingRead: %v", err)
		}
		// Cardinality: sign + audit insert + outbox insert, exactly one each.
		if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
			t.Fatalf("sign/audit/outbox = %d/%d/%d, want 1/1/1 (exactly one emit)", s, a, o)
		}
		// Verification: the signed row is tamper-evident.
		id, err := uuid.Parse(onlyRecordID(t, st))
		if err != nil {
			t.Fatalf("parse stored id: %v", err)
		}
		if valid, err := logger.Verify(ctx, id); err != nil || !valid {
			t.Fatalf("Verify = %v, %v; want true, nil", valid, err)
		}
		// Shape: action, outcome, resource, actor and the absence of metadata.
		st.mu.Lock()
		var stored *fakeAuditRow
		for _, row := range st.records {
			stored = row
		}
		gotAction, _ := stored.cols[colAction].(string)
		gotOutcome, _ := stored.cols[colOutcome].(string)
		gotResType, _ := stored.cols[colResourceType].(string)
		gotResID, _ := stored.cols[colResourceID].(string)
		gotActor, _ := stored.cols[colActorID].(string)
		gotMeta, _ := stored.cols[colMetadata].([]byte)
		st.mu.Unlock()
		if gotAction != ActionBookingRead {
			t.Errorf("stored action = %q, want %q", gotAction, ActionBookingRead)
		}
		if gotOutcome != "success" {
			t.Errorf("stored outcome = %q, want success", gotOutcome)
		}
		if gotResType != "booking" {
			t.Errorf("resource type = %q, want booking", gotResType)
		}
		if gotResID != resourceID {
			t.Errorf("resource id = %q, want %q", gotResID, resourceID)
		}
		// Actor is the hashed tenant-local sub (never the raw sub).
		wantActor, err := ResolveBookingActorID(emitterTestKid, emitterTestSub)
		if err != nil {
			t.Fatalf("ResolveBookingActorID: %v", err)
		}
		if gotActor != wantActor {
			t.Errorf("actor id = %q, want hashed sub %q", gotActor, wantActor)
		}
		// No metadata map rides a read (ADR-039 D30a/D30c): the canonical
		// form emits an empty metadata object.
		if string(gotMeta) != "{}" {
			t.Errorf("stored metadata = %s, want {} (no metadata on a read)", gotMeta)
		}
	})

	// Negatives: every violation is refused BEFORE any Log call (zero
	// sign/audit/outbox), per the unknown-key-reject, no-partial-write rule.
	negatives := []struct {
		name   string
		params ReadAuditParams
	}{
		{"empty resource id", ReadAuditParams{Action: ActionBookingRead, Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: ""}},
		{"empty kid", ReadAuditParams{Action: ActionBookingRead, Kid: "", Sub: emitterTestSub, ResourceID: resourceID}},
		{"empty sub", ReadAuditParams{Action: ActionBookingRead, Kid: emitterTestKid, Sub: "", ResourceID: resourceID}},
		{"wrong action", ReadAuditParams{Action: ActionBookingHeld, Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: resourceID}},
	}
	for _, tc := range negatives {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			err := EmitBookingRead(ctx, logger, tc.params)
			if err == nil {
				t.Fatalf("EmitBookingRead(%s): want refusal before any Log call", tc.name)
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("refused emit wrote audit: sign/audit/outbox = %d/%d/%d, want 0/0/0", s, a, o)
			}
		})
	}

	t.Run("nil logger is refused with zero Log calls", func(t *testing.T) {
		// A truly nil AuditLogger interface: logger == nil inside the emitter
		// must fire BEFORE any Log call. (A typed nil *SQLAuditLogger would
		// be a non-nil interface wrapping a nil pointer and bypass the check,
		// then panic in Log — so the test drives the interface, not the type.)
		var logger AuditLogger
		_, st, tr := newEmitterTestLogger(t)
		err := EmitBookingRead(ctx, logger, ReadAuditParams{
			Action: ActionBookingRead, Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: resourceID,
		})
		if err == nil {
			t.Fatal("nil logger must be refused")
		}
		if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
			t.Fatalf("nil-logger emit wrote audit: sign/audit/outbox = %d/%d/%d, want 0/0/0", s, a, o)
		}
	})

	t.Run("booking.read is not a transition (out-of-matrix)", func(t *testing.T) {
		// ADR-039 D30c: booking.read carries no from/to state and must not
		// route through EmitBookingTransition's matrix. lookupTransition
		// returns ok=false for it, so the transition emitter refuses before
		// any Log call — and EmitBookingRead is the only emitter that writes
		// it.
		logger, st, tr := newEmitterTestLogger(t)
		err := EmitBookingTransition(ctx, logger, TransitionParams{
			Action: ActionBookingRead, FromState: "PENDING", ToState: "HELD",
			Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: resourceID,
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.succeeded"},
		})
		if err == nil {
			t.Fatal("booking.read as a transition must be refused (out-of-matrix)")
		}
		if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
			t.Fatalf("out-of-matrix emit wrote audit: sign/audit/outbox = %d/%d/%d, want 0/0/0", s, a, o)
		}
	})
}
