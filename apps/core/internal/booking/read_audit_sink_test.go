package booking

import (
	"context"
	"strings"
	"testing"

	"github.com/csprng/core/internal/audit"
)

// Read-audit sink tests. They reuse emitterContractLogger (declared in
// audit_emitter_contract_test.go) — a recording audit.AuditLogger with the
// same seam shape the transition contract tests use — so no signer or
// database is needed and a recorded call proves the emitter accepted the record.

// TestReadAuditSinkEmitsExactlyOneSignedRecord pins the production
// SignedReadAuditSink to the ReadAuditSink port (ADR-039 D30d): one well-formed
// ReadAuditRecord produces exactly one Log call with action=booking.read, the
// derived actor (hashed tenant-local sub), and the booking resource. The sink
// defaults an empty Action to audit.ActionBookingRead.
func TestReadAuditSinkEmitsExactlyOneSignedRecord(t *testing.T) {
	ctx := context.Background()
	const (
		resourceID = "bk-read-sink-001"
		sub        = "sub-reader-alpha"
	)
	logger := &emitterContractLogger{}
	sink := &SignedReadAuditSink{Logger: logger}

	// Action empty: the sink defaults to booking.read.
	if err := sink.Record(ctx, ReadAuditRecord{
		TenantScope: fixtureKid,
		Sub:         sub,
		ResourceID:  resourceID,
	}); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if got := len(logger.calls); got != 1 {
		t.Fatalf("signed records = %d, want exactly 1", got)
	}
	call := logger.calls[0]
	if call.action != audit.ActionBookingRead {
		t.Errorf("action = %q, want %q", call.action, audit.ActionBookingRead)
	}
	if call.actor.Type != audit.ActorTypeUser {
		t.Errorf("actor type = %q, want %q", call.actor.Type, audit.ActorTypeUser)
	}
	// The actor id is the kid-scoped hash of the tenant-local sub (never the
	// raw sub). actorHashFor re-derives it independently of the code under
	// test, so the expectation is not a second spelling of ResolveBookingActorID.
	if call.actor.ID != actorHashFor(fixtureKid, sub) {
		t.Errorf("actor id = %q, want the hashed tenant-local sub %q", call.actor.ID, actorHashFor(fixtureKid, sub))
	}
	if call.resource.Type != "booking" {
		t.Errorf("resource type = %q, want booking", call.resource.Type)
	}
	if call.resource.ID != resourceID {
		t.Errorf("resource id = %q, want %q", call.resource.ID, resourceID)
	}
}

// TestReadAuditSinkRefusesEmptySub pins the D30e fail-closed rule: a read-audit
// record with no actor sub is refused BEFORE any signing call (zero Log calls),
// whether because the sub is empty or because the logger/sink is wired wrong.
func TestReadAuditSinkRefusesEmptySub(t *testing.T) {
	ctx := context.Background()
	const resourceID = "bk-read-sink-002"

	t.Run("empty sub refuses before any Log call", func(t *testing.T) {
		logger := &emitterContractLogger{}
		sink := &SignedReadAuditSink{Logger: logger}
		err := sink.Record(ctx, ReadAuditRecord{
			Action:      audit.ActionBookingRead,
			TenantScope: fixtureKid,
			Sub:         "",
			ResourceID:  resourceID,
		})
		if err == nil {
			t.Fatal("empty sub must be refused")
		}
		if !strings.Contains(err.Error(), "sub") {
			t.Errorf("error = %q, want it to mention sub", err.Error())
		}
		if got := len(logger.calls); got != 0 {
			t.Fatalf("refused record produced %d Log calls, want 0", got)
		}
	})

	t.Run("nil logger refuses with zero Log calls", func(t *testing.T) {
		logger := &emitterContractLogger{}
		sink := &SignedReadAuditSink{} // Logger zero (nil) — wiring fault.
		err := sink.Record(ctx, ReadAuditRecord{
			Action:      audit.ActionBookingRead,
			TenantScope: fixtureKid,
			Sub:         "sub-reader-alpha",
			ResourceID:  resourceID,
		})
		if err == nil {
			t.Fatal("nil logger must be refused")
		}
		if got := len(logger.calls); got != 0 {
			t.Fatalf("nil-logger record produced %d Log calls, want 0", got)
		}
	})

	t.Run("nil sink is nil-safe (no panic, no call)", func(t *testing.T) {
		logger := &emitterContractLogger{}
		var sink *SignedReadAuditSink
		err := sink.Record(ctx, ReadAuditRecord{
			Action:      audit.ActionBookingRead,
			TenantScope: fixtureKid,
			Sub:         "sub-reader-alpha",
			ResourceID:  resourceID,
		})
		if err == nil {
			t.Fatal("nil sink must be refused")
		}
		if got := len(logger.calls); got != 0 {
			t.Fatalf("nil-sink record produced %d Log calls, want 0", got)
		}
	})
}
