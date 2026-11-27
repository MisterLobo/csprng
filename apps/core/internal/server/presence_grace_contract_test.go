package server

// TKT-410b — hermetic presence-grace contract bars (AC4/AC5). The
// abrupt-disconnect carrier is the same `SessionPresenceLeft` carrier Core
// already forwards to `SessionLeft`, whose workflow branch arms grace
// (internal/session/workflow.go:537-549); the following verified same-id
// rejoin forwards `SessionJoined`, whose branch cancels grace (:533-535).
// No DB, DSN, NATS, Temporal server or port-forward is used; no Core
// production code is changed here.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/session"
	"github.com/google/uuid"
)

const (
	graceContractProvider = "provider::opaque/sub-410b"
	graceContractConsumer = "consumer::opaque/sub-410b"
)

// graceContractDeps wires the reachable no-infra seam: the same
// `fakeLiveSessionDeps` helper plus the production verifier over a
// `presenceBookingPort` fake fed to `session.NewLiveSessionService`.
func graceContractDeps(t *testing.T) (uuid.UUID, uuid.UUID, uuid.UUID, *fakeLiveSessionStarter, liveSessionTriggerDeps, presenceGateKey) {
	t.Helper()
	tenantID, bookingID, sessionID := presenceIDs()
	row := session.BookingSnapshot{
		TenantScope: tenantID.String(),
		BookingID:   bookingID.String(),
		ProviderID:  graceContractProvider,
		ConsumerID:  graceContractConsumer,
		SlotStart:   time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC),
		SlotEnd:     time.Date(2026, 11, 27, 11, 0, 0, 0, time.UTC),
	}
	verify := presenceVerifierFromService(session.NewLiveSessionService(
		nil, presenceBookingPort{row: row}, nil, nil,
	))
	starter := &fakeLiveSessionStarter{}
	deps := fakeLiveSessionDeps(tenantID, seededPresenceScope(tenantID, bookingID, sessionID), starter)
	deps.verifyPresenceParticipant = func(ctx context.Context, tenantScope, sid, bid, pid string) (bool, error) {
		return verify(ctx, tenantScope, sid, bid, pid)
	}
	key := presenceGateKey{
		tenant:      tenantID.String(),
		booking:     bookingID.String(),
		participant: graceContractProvider,
	}
	return tenantID, bookingID, sessionID, starter, deps, key
}

// graceGateState reads the process-local replay gate under its own lock; it
// is the in-process observable for whether a same-id rejoin is admitted.
func graceGateState(key presenceGateKey) (joinAccepted, leaveAccepted bool) {
	liveSessionPresenceGate.mu.Lock()
	defer liveSessionPresenceGate.mu.Unlock()
	return presenceGateAccepts(session.EventSessionPresenceJoined, key),
		presenceGateAccepts(session.EventSessionPresenceLeft, key)
}

func graceContractSignal(t *testing.T, starter *fakeLiveSessionStarter, index int, wantName string, tenantID, bookingID, sessionID uuid.UUID) {
	t.Helper()
	if len(starter.signals) <= index {
		t.Fatalf("signal[%d] missing: %+v", index, starter.signals)
	}
	got := starter.signals[index]
	wantWorkflowID := tenantID.String() + ":session:lifecycle:" + sessionID.String()
	if got.workflowID != wantWorkflowID || got.runID != "" || got.name != wantName {
		t.Fatalf("signal[%d] = %+v, want %s on %s", index, got, wantName, wantWorkflowID)
	}
	arg, ok := got.arg.(session.LiveSessionSignal)
	if !ok || arg.TenantScope != tenantID.String() || arg.SessionID != sessionID.String() ||
		arg.BookingID != bookingID.String() || arg.ParticipantID != graceContractProvider {
		t.Fatalf("signal[%d] closed payload = %+v", index, got.arg)
	}
	if len(starter.options) != 0 {
		t.Fatalf("presence started a workflow: %+v", starter.options)
	}
}

// AC4 — the abrupt-disconnect carrier (`SessionPresenceLeft` with the same
// opaque participant id) is verified and forwarded as `SessionLeft`, the
// signal that arms grace. The replay gate drops the key only on that
// success, so a same-id rejoin becomes admissible afterward.
func TestDisconnectPresenceArmsGrace(t *testing.T) {
	defer withLiveSessionLogger(t)()
	defer withFreshPresenceGate(t)()
	ctx := context.Background()
	tenantID, bookingID, sessionID, starter, deps, key := graceContractDeps(t)

	if err := processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID,
		graceContractProvider, session.EventSessionPresenceJoined); err != nil {
		t.Fatalf("recorded join: %v", err)
	}
	graceContractSignal(t, starter, 0, session.SignalSessionJoined, tenantID, bookingID, sessionID)

	// Before the disconnect carrier the key is still present: a same-id
	// rejoin would be refused by the process-local gate.
	joinBefore, _ := graceGateState(key)
	if joinBefore {
		t.Fatal("same-id rejoin was admitted before the disconnect carrier")
	}

	// This is the carrier an abrupt socket close now publishes.
	if err := processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID,
		graceContractProvider, session.EventSessionPresenceLeft); err != nil {
		t.Fatalf("abrupt disconnect carrier: %v", err)
	}
	graceContractSignal(t, starter, 1, session.SignalSessionLeft, tenantID, bookingID, sessionID)
	if len(starter.signals) != 2 {
		t.Fatalf("disconnect carrier signalled more than once: %+v", starter.signals)
	}

	joinAfter, leaveAfter := graceGateState(key)
	if !joinAfter || leaveAfter {
		t.Fatalf("gate after disconnect: rejoin=%v replayed-leave=%v", joinAfter, leaveAfter)
	}
	t.Log("DISCONNECT_PRESENCE_ARMS_GRACE")
}

// AC5 — the verified same-id join after that carrier reaches the workflow as
// `SessionJoined`, the signal that cancels grace, and is committed to the
// replay gate. A replay of that join is then dropped without another signal.
func TestRejoinPresenceCancelsGrace(t *testing.T) {
	defer withLiveSessionLogger(t)()
	defer withFreshPresenceGate(t)()
	ctx := context.Background()
	tenantID, bookingID, sessionID, starter, deps, key := graceContractDeps(t)

	for _, event := range []string{
		session.EventSessionPresenceJoined,
		session.EventSessionPresenceLeft,
	} {
		if err := processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID,
			graceContractProvider, event); err != nil {
			t.Fatalf("pre-rejoin %s: %v", event, err)
		}
	}
	graceContractSignal(t, starter, 0, session.SignalSessionJoined, tenantID, bookingID, sessionID)
	graceContractSignal(t, starter, 1, session.SignalSessionLeft, tenantID, bookingID, sessionID)
	if len(starter.signals) != 2 {
		t.Fatalf("pre-rejoin signals = %d, want 2: %+v", len(starter.signals), starter.signals)
	}

	if joinBefore, _ := graceGateState(key); !joinBefore {
		t.Fatal("same-id rejoin refused after the disconnect carrier")
	}
	if err := processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID,
		graceContractProvider, session.EventSessionPresenceJoined); err != nil {
		t.Fatalf("same-id rejoin: %v", err)
	}
	graceContractSignal(t, starter, 2, session.SignalSessionJoined, tenantID, bookingID, sessionID)
	if len(starter.signals) != 3 {
		t.Fatalf("after-rejoin signals = %d, want 3: %+v", len(starter.signals), starter.signals)
	}

	joinAfter, leaveAfter := graceGateState(key)
	if joinAfter || !leaveAfter {
		t.Fatalf("gate after rejoin: rejoin=%v leave=%v", joinAfter, leaveAfter)
	}
	// The replay gate is unchanged by a repeated join: no fourth signal.
	if err := processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID,
		graceContractProvider, session.EventSessionPresenceJoined); err != nil {
		t.Fatalf("replayed rejoin: %v", err)
	}
	if len(starter.signals) != 3 {
		t.Fatalf("replayed rejoin signalled again: %+v", starter.signals)
	}
	t.Log("REJOIN_PRESENCE_CANCELS_GRACE")
}
