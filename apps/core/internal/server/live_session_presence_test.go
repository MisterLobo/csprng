package server

// TKT-207ah — hermetic presence bridge bars. No NATS, Postgres or Temporal
// venue: the tenant context, recorded job, authoritative booking read and
// signaller are the same fakes the TKT-207ab suite uses.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/session"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
)

// opaque ids are deliberately NOT uuids: any parse step on the participant
// path would refuse them and fail these tests.
const (
	presenceProvider = "provider::opaque/sub-207ah"
	presenceConsumer = "consumer::opaque/sub-207ah"
)

type presenceMessage struct {
	data   []byte
	header nats.Header
	acked  int
	term   int
	nak    int
}

func (m *presenceMessage) Data() []byte                         { return m.data }
func (m *presenceMessage) Header() nats.Header                  { return m.header }
func (m *presenceMessage) Ack() error                           { m.acked++; return nil }
func (m *presenceMessage) Nak() error                           { m.nak++; return nil }
func (m *presenceMessage) Term() error                          { m.term++; return nil }
func (m *presenceMessage) Metadata() (*nats.MsgMetadata, error) { return nil, nil }

func presenceCarrierMessage(t *testing.T, tenantID, bookingID, participantID, eventType string) *presenceMessage {
	t.Helper()
	payload, err := json.Marshal(liveSessionPayload{
		TenantID: tenantID, BookingID: bookingID, ParticipantID: participantID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &presenceMessage{
		data: payload,
		header: nats.Header{
			liveSessionTenantHeader: {tenantID},
			liveSessionEventHeader:  {eventType},
		},
	}
}

type presenceBookingPort struct {
	row session.BookingSnapshot
	err error
}

func (p presenceBookingPort) LoadBooking(context.Context, string, string) (session.BookingSnapshot, error) {
	return p.row, p.err
}

// presenceIDs returns the three stable opaque ids used across the tests.
func presenceIDs() (uuid.UUID, uuid.UUID, uuid.UUID) {
	return uuid.MustParse("61111111-2222-4333-8444-555555555555"),
		uuid.MustParse("62222222-3333-4444-8555-666666666666"),
		uuid.MustParse("63333333-4444-4555-8666-777777777777")
}

func seededPresenceScope(tenantID, bookingID, sessionID uuid.UUID) *fakeLiveSessionScope {
	workflowID := fmt.Sprintf("%s:session:lifecycle:%s", tenantID, sessionID)
	return &fakeLiveSessionScope{jobs: map[string]fakeLiveSessionJob{
		tenantID.String() + ":" + bookingID.String(): {
			tenantID: tenantID.String(), bookingID: bookingID,
			sessionID: sessionID, workflowID: workflowID,
		},
	}}
}

func withFreshPresenceGate(t *testing.T) func() {
	t.Helper()
	resetLiveSessionPresenceGate()
	return resetLiveSessionPresenceGate
}

// AC10 — a verified carrier reaches the recorded workflow with the closed
// payload and exactly one opaque participant id; leave follows join.
func TestSignalPresenceVerifiedForward(t *testing.T) {
	defer withLiveSessionLogger(t)()
	defer withFreshPresenceGate(t)()
	ctx := context.Background()
	tenantID, bookingID, sessionID := presenceIDs()
	scope := seededPresenceScope(tenantID, bookingID, sessionID)
	starter := &fakeLiveSessionStarter{}
	deps := fakeLiveSessionDeps(tenantID, scope, starter)
	verifyCalls := 0
	deps.verifyPresenceParticipant = func(_ context.Context, tenantScope, sid, bid, pid string) (bool, error) {
		verifyCalls++
		if tenantScope != tenantID.String() || sid != sessionID.String() ||
			bid != bookingID.String() || pid != presenceProvider {
			t.Fatalf("verifier operands = %q/%q/%q/%q", tenantScope, sid, bid, pid)
		}
		return true, nil
	}

	if err := processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID,
		presenceProvider, session.EventSessionPresenceJoined); err != nil {
		t.Fatalf("verified join: %v", err)
	}
	if len(starter.signals) != 1 {
		t.Fatalf("signals = %d, want 1", len(starter.signals))
	}
	joined := starter.signals[0]
	wantWorkflowID := tenantID.String() + ":session:lifecycle:" + sessionID.String()
	if joined.workflowID != wantWorkflowID || joined.runID != "" ||
		joined.name != session.SignalSessionJoined {
		t.Fatalf("join signal = %+v", joined)
	}
	arg, ok := joined.arg.(session.LiveSessionSignal)
	if !ok || arg.TenantScope != tenantID.String() || arg.SessionID != sessionID.String() ||
		arg.BookingID != bookingID.String() || arg.ParticipantID != presenceProvider {
		t.Fatalf("closed join payload = %+v", joined.arg)
	}

	if err := processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID,
		presenceProvider, session.EventSessionPresenceLeft); err != nil {
		t.Fatalf("verified leave: %v", err)
	}
	if len(starter.signals) != 2 {
		t.Fatalf("signals = %d, want 2", len(starter.signals))
	}
	left := starter.signals[1]
	if left.workflowID != wantWorkflowID || left.name != session.SignalSessionLeft {
		t.Fatalf("leave signal = %+v", left)
	}
	arg, ok = left.arg.(session.LiveSessionSignal)
	if !ok || arg.ParticipantID != presenceProvider {
		t.Fatalf("closed leave payload = %+v", left.arg)
	}
	if verifyCalls != 2 || scope.lookups != 2 {
		t.Fatalf("verifier calls=%d lookups=%d, want 2 each", verifyCalls, scope.lookups)
	}
	if len(starter.options) != 0 {
		t.Fatalf("presence started a workflow: %v", starter.options)
	}
}

// AC11 — eight refusal cases: no signal reaches the workflow for a repeated
// join, a replayed leave, a leave without a join, a non-party participant,
// a missing tenant context, a missing job, a nil signaller or a nil verifier.
func TestPresenceFailClosed(t *testing.T) {
	defer withLiveSessionLogger(t)()
	ctx := context.Background()
	tenantID, bookingID, sessionID := presenceIDs()
	base := func() (liveSessionTriggerDeps, *fakeLiveSessionStarter) {
		starter := &fakeLiveSessionStarter{}
		deps := fakeLiveSessionDeps(tenantID, seededPresenceScope(tenantID, bookingID, sessionID), starter)
		deps.verifyPresenceParticipant = func(context.Context, string, string, string, string) (bool, error) {
			return true, nil
		}
		return deps, starter
	}
	forward := func(t *testing.T, deps liveSessionTriggerDeps, event, participant string) error {
		t.Helper()
		return processLiveSessionPresenceMessage(ctx, deps, tenantID.String(), bookingID, participant, event)
	}

	// (1) repeated join and (2) replayed leave: only the first of each
	// reaches the signaller; the second and third are dropped by the gate.
	defer withFreshPresenceGate(t)()
	deps, starter := base()
	if err := forward(t, deps, session.EventSessionPresenceJoined, presenceProvider); err != nil {
		t.Fatalf("first join: %v", err)
	}
	if err := forward(t, deps, session.EventSessionPresenceJoined, presenceProvider); err != nil {
		t.Fatalf("repeated join: %v", err)
	}
	if err := forward(t, deps, session.EventSessionPresenceLeft, presenceProvider); err != nil {
		t.Fatalf("first leave: %v", err)
	}
	if err := forward(t, deps, session.EventSessionPresenceLeft, presenceProvider); err != nil {
		t.Fatalf("replayed leave: %v", err)
	}
	if len(starter.signals) != 2 || starter.signals[0].name != session.SignalSessionJoined ||
		starter.signals[1].name != session.SignalSessionLeft {
		t.Fatalf("replay changed state: %+v", starter.signals)
	}

	// (3) leave without a recorded join.
	defer withFreshPresenceGate(t)()
	deps, starter = base()
	if err := forward(t, deps, session.EventSessionPresenceLeft, presenceConsumer); err != nil {
		t.Fatalf("leave without join: %v", err)
	}
	if len(starter.signals) != 0 {
		t.Fatalf("leave without join signalled: %+v", starter.signals)
	}

	// (4) a participant not on the authoritative pair.
	defer withFreshPresenceGate(t)()
	deps, starter = base()
	deps.verifyPresenceParticipant = func(context.Context, string, string, string, string) (bool, error) {
		return false, nil
	}
	if err := forward(t, deps, session.EventSessionPresenceJoined, "forged-participant"); err == nil {
		t.Fatal("forged participant was accepted")
	}
	if len(starter.signals) != 0 {
		t.Fatalf("forged participant signalled: %+v", starter.signals)
	}

	// (5) missing tenant context: a zero channel is refused before any
	// scope is opened or any signal sent.
	defer withFreshPresenceGate(t)()
	deps, starter = base()
	deps.resolveTenant = func(context.Context, uuid.UUID) (authz.TenantChannel, error) {
		return authz.TenantChannel{}, nil
	}
	opened := 0
	deps.openScope = func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) {
		opened++
		return seededPresenceScope(tenantID, bookingID, sessionID), nil
	}
	if err := forward(t, deps, session.EventSessionPresenceJoined, presenceProvider); err == nil {
		t.Fatal("zero tenant channel was accepted")
	}
	if opened != 0 || len(starter.signals) != 0 {
		t.Fatalf("zero channel: opened=%d signals=%d", opened, len(starter.signals))
	}

	// (6) missing job: no workflow id, no signal, no start.
	defer withFreshPresenceGate(t)()
	deps, starter = base()
	deps.openScope = func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) {
		return &fakeLiveSessionScope{jobs: map[string]fakeLiveSessionJob{}}, nil
	}
	if err := forward(t, deps, session.EventSessionPresenceJoined, presenceProvider); err != nil {
		t.Fatalf("missing job: %v", err)
	}
	if len(starter.signals) != 0 || len(starter.options) != 0 {
		t.Fatalf("missing job started or signalled: %+v / %+v", starter.signals, starter.options)
	}

	// (7) nil signaller.
	defer withFreshPresenceGate(t)()
	deps, starter = base()
	deps.signals = nil
	if err := forward(t, deps, session.EventSessionPresenceJoined, presenceProvider); err == nil {
		t.Fatal("nil signaller was accepted")
	}
	if len(starter.signals) != 0 {
		t.Fatalf("nil signaller signalled: %+v", starter.signals)
	}

	// (8) nil verifier.
	defer withFreshPresenceGate(t)()
	deps, starter = base()
	deps.verifyPresenceParticipant = nil
	if err := forward(t, deps, session.EventSessionPresenceJoined, presenceProvider); err == nil {
		t.Fatal("nil verifier was accepted")
	}
	if len(starter.signals) != 0 {
		t.Fatalf("nil verifier signalled: %+v", starter.signals)
	}
}

// AC12 — the opaque participant id survives liveSessionPayload ->
// consumeLiveSessionMessage -> the narrow presence branch -> the closed
// signal payload as a byte-exact string, with no uuid conversion.
func TestPresenceParticipantIDSurvivesCarrier(t *testing.T) {
	defer withLiveSessionLogger(t)()
	defer withFreshPresenceGate(t)()
	field, ok := reflect.TypeOf(liveSessionPayload{}).FieldByName("ParticipantID")
	if !ok || field.Type.Kind() != reflect.String || field.Tag.Get("json") != "participant_id" {
		t.Fatalf("payload participant field = %+v", field)
	}
	signalField, ok := reflect.TypeOf(session.LiveSessionSignal{}).FieldByName("ParticipantID")
	if !ok || signalField.Type.Kind() != reflect.String {
		t.Fatalf("signal participant field = %+v", signalField)
	}

	ctx := context.Background()
	tenantID, bookingID, sessionID := presenceIDs()
	starter := &fakeLiveSessionStarter{}
	deps := fakeLiveSessionDeps(tenantID, seededPresenceScope(tenantID, bookingID, sessionID), starter)
	verifiedID := ""
	deps.verifyPresenceParticipant = func(_ context.Context, _, _, _, pid string) (bool, error) {
		verifiedID = pid
		return true, nil
	}

	opaque := "sub:207ah/does-not-parse-as-uuid"
	msg := presenceCarrierMessage(t, tenantID.String(), bookingID.String(), opaque, session.EventSessionPresenceJoined)
	if err := consumeLiveSessionMessage(ctx, deps, msg); err != nil {
		t.Fatalf("consumer: %v", err)
	}
	if msg.acked != 1 || msg.nak != 0 || msg.term != 0 {
		t.Fatalf("settle = ack %d / nak %d / term %d", msg.acked, msg.nak, msg.term)
	}
	if verifiedID != opaque {
		t.Fatalf("verifier saw %q, want byte-exact %q", verifiedID, opaque)
	}
	if len(starter.signals) != 1 {
		t.Fatalf("signals = %d, want 1", len(starter.signals))
	}
	arg, ok := starter.signals[0].arg.(session.LiveSessionSignal)
	if !ok || arg.ParticipantID != opaque {
		t.Fatalf("closed payload = %+v, want opaque %q", starter.signals[0].arg, opaque)
	}
}

// AC13 — the production verifier compares byte-exact strings from the
// authoritative BookingSnapshot; no uuid parse touches the opaque id and
// every non-match is refused before a signal.
func TestPresenceOpaqueParticipantIDVerifiedWithoutParse(t *testing.T) {
	defer withLiveSessionLogger(t)()
	defer withFreshPresenceGate(t)()

	for _, name := range []string{"ProviderID", "ConsumerID"} {
		field, found := reflect.TypeOf(session.BookingSnapshot{}).FieldByName(name)
		if !found || field.Type.Kind() != reflect.String {
			t.Fatalf("BookingSnapshot.%s is %v, want string", name, field.Type)
		}
	}

	tenantID, bookingID, sessionID := presenceIDs()
	row := session.BookingSnapshot{
		TenantScope: tenantID.String(), BookingID: bookingID.String(),
		ProviderID: presenceProvider, ConsumerID: presenceConsumer,
		SlotStart: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC),
		SlotEnd:   time.Date(2026, 11, 27, 11, 0, 0, 0, time.UTC),
	}
	verify := presenceVerifierFromService(session.NewLiveSessionService(
		nil, presenceBookingPort{row: row}, nil, nil,
	))
	ctx := context.Background()
	for _, id := range []string{presenceProvider, presenceConsumer} {
		ok, err := verify(ctx, row.TenantScope, sessionID.String(), row.BookingID, id)
		if err != nil || !ok {
			t.Fatalf("byte-exact id %q: ok=%v err=%v", id, ok, err)
		}
	}
	for _, id := range []string{
		"", "provider::opaque/sub-207AH", " provider::opaque/sub-207ah",
		"provider::opaque/sub-207ah ", "provider::opaque/sub-207ah/suffix",
		"11111111-1111-4111-8111-111111111111",
	} {
		ok, err := verify(ctx, row.TenantScope, sessionID.String(), row.BookingID, id)
		if ok {
			t.Fatalf("non-matching id %q accepted (err=%v)", id, err)
		}
	}
	// A read error and a nil service also refuse.
	failing := presenceVerifierFromService(session.NewLiveSessionService(
		nil, presenceBookingPort{err: errors.New("booking read unavailable")}, nil, nil,
	))
	if ok, err := failing(ctx, row.TenantScope, sessionID.String(), row.BookingID, presenceProvider); err == nil || ok {
		t.Fatalf("read error accepted: ok=%v err=%v", ok, err)
	}
	if ok, err := presenceVerifierFromService(nil)(ctx, row.TenantScope, sessionID.String(), row.BookingID, presenceProvider); err == nil || ok {
		t.Fatalf("nil service accepted: ok=%v err=%v", ok, err)
	}

	// End-to-end: the same production verifier wired into the consumer
	// sends nothing for a forged id and exactly one signal for a party.
	starter := &fakeLiveSessionStarter{}
	deps := fakeLiveSessionDeps(tenantID, seededPresenceScope(tenantID, bookingID, sessionID), starter)
	deps.verifyPresenceParticipant = func(ctx context.Context, _, _, _, pid string) (bool, error) {
		return verify(ctx, row.TenantScope, sessionID.String(), row.BookingID, pid)
	}
	forged := presenceCarrierMessage(t, tenantID.String(), bookingID.String(), "forged::opaque", session.EventSessionPresenceJoined)
	// A refusal is settled with Nak (the message's Nak fake returns nil),
	// never with a workflow signal.
	if err := consumeLiveSessionMessage(ctx, deps, forged); err != nil {
		t.Fatalf("forged consumer settle: %v", err)
	}
	if forged.nak != 1 || forged.acked != 0 || len(starter.signals) != 0 || len(starter.options) != 0 {
		t.Fatalf("forged carrier changed state: nak=%d ack=%d signals=%+v starts=%d",
			forged.nak, forged.acked, starter.signals, len(starter.options))
	}
	party := presenceCarrierMessage(t, tenantID.String(), bookingID.String(), presenceConsumer, session.EventSessionPresenceJoined)
	if err := consumeLiveSessionMessage(ctx, deps, party); err != nil {
		t.Fatalf("party carrier: %v", err)
	}
	if len(starter.signals) != 1 {
		t.Fatalf("party carrier signals = %d, want 1", len(starter.signals))
	}
}
