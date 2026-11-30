package session

import (
	"errors"
	"time"

	"github.com/csprng/core/internal/booking"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

// The ADR-051 / ADR-052 live-session saga on Temporal, in csprng-saga.
//
// DETERMINISM: this file is the workflow BODY. It reads time only through
// workflow.Now(ctx), waits only on Temporal timers and signals, and performs
// no direct I/O. All state and money decisions are activity results from
// service.go. The single injected domain clock lives in the service, never
// here (AC38).
//
// TIMERS: no-show is armed at create from slot_start + the product no-show
// bound; slot-end is armed at create from the booking's slot_end; grace is
// armed when the last participant leaves. Every timer carries a stable
// LiveSessionTimerID summary. A reschedule is detected by re-reading the
// authoritative booking row at fire; a changed slot cancels the old timers
// and re-arms from the new row, with no stale end and no stale money (AC36).

const (
	// WorkflowTypeLiveSession is both the registered workflow type and the
	// task queue (booking/workflow.go mirrors this with WorkflowTypeCreate).
	WorkflowTypeLiveSession = "LiveSession"

	// ActivityNamePrefix produces the seven pinned activity names below.
	ActivityNamePrefix = "LiveSession"
)

// Activity names are string-named on the wire; a mismatch with registration
// would fail at runtime against a deployed worker.
const (
	ActivityCheckIdempotency        = ActivityNamePrefix + "CheckIdempotency"
	ActivityLoadBooking             = ActivityNamePrefix + "LoadBooking"
	ActivityCreateSession           = ActivityNamePrefix + "CreateSession"
	ActivityMarkLive                = ActivityNamePrefix + "MarkLive"
	ActivityLoadSessionState        = ActivityNamePrefix + "LoadSessionState"
	ActivityEndSession              = ActivityNamePrefix + "EndSession"
	ActivitySettleSession           = ActivityNamePrefix + "SettleSession"
	ActivityTriggerRecordingConsent = ActivityNamePrefix + "TriggerRecordingConsent"
)

// Signal names (ADR-051 D6). All three carry the SAME closed payload shape.
const (
	SignalSessionJoined = "SessionJoined"
	SignalSessionLeft   = "SessionLeft"
	SignalSessionEnded  = "SessionEnded"
)

// Presence carrier kinds (TKT-207ah). These are JetStream `event_type`
// header values from Signal, NOT Temporal signal names: they map onto the
// two existing join/left signals above, so the Temporal set stays closed.
const (
	EventSessionPresenceJoined = "SessionPresenceJoined"
	EventSessionPresenceLeft   = "SessionPresenceLeft"
)

// ReconciliationSignalForEvent is the outbox-event -> closed-signal seam.
// The TKT-207aa cancel event is carried into an already-running workflow as
// the existing SessionEnded signal (ADR-051 D6, ADR-052 D3); the TKT-207ah
// presence carrier kinds map to the existing join/left signals. No fourth
// signal type and no new payload field is introduced. The consumer in
// internal/server calls this helper, and the hermetic session tests drive
// the same seam. A confirm event is a workflow START, not a signal, so it
// maps to none.
func ReconciliationSignalForEvent(eventType string) (string, bool) {
	switch eventType {
	case booking.EventBookingCancelled:
		return SignalSessionEnded, true
	case EventSessionPresenceJoined:
		return SignalSessionJoined, true
	case EventSessionPresenceLeft:
		return SignalSessionLeft, true
	default:
		return "", false
	}
}

// IsPresenceEvent classifies a carrier kind without duplicating the two
// literals at the consumer. Only the closed presence set is recognized.
func IsPresenceEvent(eventType string) bool {
	return eventType == EventSessionPresenceJoined || eventType == EventSessionPresenceLeft
}

// Timer identity suffixes, appended to the workflow ID.
const (
	TimerSuffixNoShow  = ":no-show"
	TimerSuffixSlotEnd = ":slot-end"
	TimerSuffixGrace   = ":grace"
)

// Activity execution pins, identical to booking/workflow.go.
const (
	ActivityTimeout     = time.Minute
	ActivityMaxAttempts = 3
)

// LiveSessionStartInput is the caller's input: three opaque ids only. It
// matches the caller's JSON field names in
// apps/core/internal/server/live_session_trigger.go.
type LiveSessionStartInput struct {
	TenantID  string `json:"tenant_id"`
	BookingID string `json:"booking_id"`
	SessionID string `json:"session_id"`
}

// LiveSessionSignal is the CLOSED signal payload set: the three opaque
// references plus exactly ONE opaque participant id drawn from the booking
// row's provider_id/consumer_id. No status, amount, slot time or PII field
// exists here (AC21). The participant id is re-verified against the booking
// row before it can attribute a no-show (AC32).
type LiveSessionSignal struct {
	TenantScope   string `json:"tenant_scope"`
	SessionID     string `json:"session_id"`
	BookingID     string `json:"booking_id"`
	ParticipantID string `json:"participant_id"`
}

// signalEvent pairs the closed payload with the signal NAME that delivered
// it. The kind is local to the workflow and never serialized: a sender
// cannot assert a status by putting one in the payload.
type signalEvent struct {
	kind string
	sig  LiveSessionSignal
}

// LiveSessionResult is the workflow's return value: opaque ids, state and
// counts. It carries no amount and no participant identity.
type LiveSessionResult struct {
	SessionID           string
	WorkflowID          string
	Replayed            bool
	Status              string
	EndReason           EndReason
	Timer               string
	Joined              int
	IgnoredSignals      int
	Reschedules         int
	RefundTriggered     bool
	ProviderCompensated bool
	ConsentTriggered    bool
}

// ValidateTenantScope is the same structural check booking uses before an
// id is embedded in a workflow ID or a schema name. A ':' bearing scope
// cannot forge another tenant's key (AC34).
func ValidateTenantScope(scope string) error {
	return booking.ValidateTenantScope(scope)
}

// ParseOpaqueID validates one opaque uuid reference before it reaches an ID
// builder or a store query.
func ParseOpaqueID(what, value string) (string, error) {
	if err := booking.ValidateOpaqueRef(what, value, true); err != nil {
		return "", err
	}
	return value, nil
}

// LiveSessionWorkflowID builds `{tenant}:session:lifecycle:{session_id}`
// (ADR-051 D4). Tenant first, opaque ids only; a ':' bearing scope is
// refused by ValidateTenantScope.
func LiveSessionWorkflowID(tenantScope, sessionID string) (string, error) {
	if err := ValidateTenantScope(tenantScope); err != nil {
		return "", err
	}
	if _, err := ParseOpaqueID("session id", sessionID); err != nil {
		return "", err
	}
	return tenantScope + ":session:lifecycle:" + sessionID, nil
}

// LiveSessionTimerID is the stable, operator-visible identity of one of the
// saga's timers: the workflow ID plus one closed suffix.
func LiveSessionTimerID(tenantScope, sessionID, suffix string) (string, error) {
	base, err := LiveSessionWorkflowID(tenantScope, sessionID)
	if err != nil {
		return "", err
	}
	switch suffix {
	case TimerSuffixNoShow, TimerSuffixSlotEnd, TimerSuffixGrace:
		return base + suffix, nil
	default:
		return "", errors.New("live session: unknown timer suffix")
	}
}

// LiveSessionSignalID is the identity key for one of the three signal
// channels. It derives from the same validated prefix as the workflow ID,
// so a ':' bearing tenant scope cannot forge a signal key either (AC34).
func LiveSessionSignalID(tenantScope, sessionID, signalName string) (string, error) {
	base, err := LiveSessionWorkflowID(tenantScope, sessionID)
	if err != nil {
		return "", err
	}
	switch signalName {
	case SignalSessionJoined, SignalSessionLeft, SignalSessionEnded:
		return base + ":signal:" + signalName, nil
	default:
		return "", errors.New("live session: unknown signal name")
	}
}

// RegisterLiveSessionWorker registers the workflow and activity set by
// STRING NAME on the LiveSession task queue. The caller MUST construct the
// worker with worker.Options{DisableRegistrationAliasing: true}, exactly as
// booking does, or the names can resolve to the wrong binding.
func RegisterLiveSessionWorker(w worker.Registry, service *LiveSessionService) {
	w.RegisterWorkflowWithOptions(LiveSessionWorkflow,
		workflow.RegisterOptions{Name: WorkflowTypeLiveSession})
	w.RegisterActivityWithOptions(&LiveSessionActivities{Service: service},
		activity.RegisterOptions{Name: ActivityNamePrefix})
}

// liveTimer binds one Temporal timer to its cancellable context and stable
// identity. Cancellation in this SDK version cancels the context, so the
// generation field distinguishes a fired timer from a cancelled one after
// Select resolves both futures.
type liveTimer struct {
	kind   string
	id     string
	delay  time.Duration
	ctx    workflow.Context
	cancel workflow.CancelFunc
	future workflow.Future
	gen    int
}

func armLiveTimer(ctx workflow.Context, kind, id string, delay time.Duration, gen int) *liveTimer {
	if delay < time.Nanosecond {
		// A non-positive delay is not a product value: it means the
		// deadline already passed before create. One nanosecond is the
		// smallest representable wait and keeps the timer identity and
		// re-read discipline identical to a future deadline.
		delay = time.Nanosecond
	}
	timerCtx, cancel := workflow.WithCancel(ctx)
	return &liveTimer{
		kind: kind, id: id, delay: delay, ctx: timerCtx, cancel: cancel,
		future: workflow.NewTimerWithOptions(timerCtx, delay, workflow.TimerOptions{Summary: id}),
		gen:    gen,
	}
}

// delayTo returns a Temporal-safe non-negative delay to a logical instant.
func delayTo(now, deadline time.Time) time.Duration {
	if deadline.Before(now) {
		return time.Nanosecond
	}
	d := deadline.Sub(now)
	if d < time.Nanosecond {
		return time.Nanosecond
	}
	return d
}

// LiveSessionWorkflow supervises one confirmed booking's session lifecycle.
func LiveSessionWorkflow(ctx workflow.Context, input LiveSessionStartInput) (LiveSessionResult, error) {
	logger := workflow.GetLogger(ctx)

	if err := validateStart(input); err != nil {
		return LiveSessionResult{}, temporal.NewNonRetryableApplicationError(
			"live session arguments are invalid", "invalid-args", err)
	}
	workflowID, err := LiveSessionWorkflowID(input.TenantID, input.SessionID)
	if err != nil {
		return LiveSessionResult{}, temporal.NewNonRetryableApplicationError(
			"live session workflow id is invalid", "invalid-workflow-id", err)
	}
	noShowID, err := LiveSessionTimerID(input.TenantID, input.SessionID, TimerSuffixNoShow)
	if err != nil {
		return LiveSessionResult{}, err
	}
	slotEndID, err := LiveSessionTimerID(input.TenantID, input.SessionID, TimerSuffixSlotEnd)
	if err != nil {
		return LiveSessionResult{}, err
	}

	actx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: ActivityTimeout,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: ActivityMaxAttempts},
	})

	// Idempotency gate: a replay returns the row and arms NOTHING.
	var idem IdempotencyOutcome
	if err := workflow.ExecuteActivity(actx, ActivityCheckIdempotency, input).Get(actx, &idem); err != nil {
		return LiveSessionResult{}, err
	}
	if idem.Exists {
		logger.Info("live session replayed", "session_id", input.SessionID, "status", idem.Status)
		return LiveSessionResult{SessionID: input.SessionID, Replayed: true, Status: idem.Status}, nil
	}

	// The authoritative booking row is the ONLY source of participants,
	// slot window, product bounds and fee values.
	var bookingRow BookingSnapshot
	if err := workflow.ExecuteActivity(actx, ActivityLoadBooking, input).Get(actx, &bookingRow); err != nil {
		return LiveSessionResult{}, err
	}
	if err := bookingRow.Validate(); err != nil {
		return LiveSessionResult{}, temporal.NewNonRetryableApplicationError(
			"authoritative booking row is incomplete", "invalid-booking", err)
	}
	if bookingRow.BookingID != input.BookingID {
		return LiveSessionResult{}, temporal.NewNonRetryableApplicationError(
			"booking id mismatch", "invalid-booking", ErrStaleBookingObservation)
	}

	// Create uses the caller-supplied session id and never mints one.
	var created SessionSnapshot
	if err := workflow.ExecuteActivity(actx, ActivityCreateSession, CreateSessionInput{
		Start: input, Booking: bookingRow,
	}).Get(actx, &created); err != nil {
		return LiveSessionResult{}, err
	}
	result := LiveSessionResult{SessionID: input.SessionID, WorkflowID: workflowID, Status: created.Status, Timer: TimerSuffixNoShow}

	now := workflow.Now(ctx)
	gen := 0
	noShow := armLiveTimer(ctx, TimerSuffixNoShow, noShowID,
		delayTo(now, bookingRow.SlotStart.Add(bookingRow.NoShowBound)), gen)
	slotEnd := armLiveTimer(ctx, TimerSuffixSlotEnd, slotEndID,
		delayTo(now, bookingRow.SlotEnd), gen)
	var grace *liveTimer

	joined := make(map[string]bool) // verified participant ids
	present := make(map[string]bool)
	markLiveDone := false

	joinedCh := workflow.GetSignalChannel(ctx, SignalSessionJoined)
	leftCh := workflow.GetSignalChannel(ctx, SignalSessionLeft)
	endedCh := workflow.GetSignalChannel(ctx, SignalSessionEnded)

	// reArmFrom re-reads the authoritative row at fire, refuses a stale
	// observation, and re-arms both create-time timers from the new slot.
	reArmFrom := func(fresh BookingSnapshot) error {
		if err := fresh.Validate(); err != nil {
			return ErrBookingReadUnavailable
		}
		if fresh.Cancelled() {
			// A cancelled booking has no future timer: this is the
			// fail-closed half of "never re-arm after cancellation".
			return ErrStaleBookingObservation
		}
		if fresh.SlotStart.Equal(bookingRow.SlotStart) && fresh.SlotEnd.Equal(bookingRow.SlotEnd) {
			return nil
		}
		gen++
		noShow.cancel()
		slotEnd.cancel()
		bookingRow = fresh
		now = workflow.Now(ctx)
		noShow = armLiveTimer(ctx, TimerSuffixNoShow, noShowID,
			delayTo(now, fresh.SlotStart.Add(fresh.NoShowBound)), gen)
		slotEnd = armLiveTimer(ctx, TimerSuffixSlotEnd, slotEndID,
			delayTo(now, fresh.SlotEnd), gen)
		result.Reschedules++
		logger.Info("live session re-armed from re-read slot", "session_id", input.SessionID)
		return nil
	}

	endAndSettle := func(reason EndReason, timerID string) (LiveSessionResult, error) {
		if noShow != nil {
			noShow.cancel()
		}
		slotEnd.cancel()
		if grace != nil {
			grace.cancel()
		}
		var ended SessionSnapshot
		err := workflow.ExecuteActivity(actx, ActivityEndSession, EndSessionInput{
			Start: input, Reason: reason,
			ObservedSlotStart: bookingRow.SlotStart, ObservedSlotEnd: bookingRow.SlotEnd,
			JoinedProviderID: firstMatching(joined, bookingRow.ProviderID),
			JoinedConsumerID: firstMatching(joined, bookingRow.ConsumerID),
			TimerID:          timerID, FiredAt: workflow.Now(ctx),
		}).Get(actx, &ended)
		if err != nil {
			return LiveSessionResult{}, err
		}
		result.Status = ended.Status
		result.EndReason = reason
		result.Timer = timerID
		result.RefundTriggered = ended.NoShow.RefundConsumer
		result.ProviderCompensated = ended.NoShow.ProviderCompensation
		var settled SettleResult
		if err := workflow.ExecuteActivity(actx, ActivitySettleSession, SettleSessionInput{
			Start: input, SessionID: input.SessionID, EndReason: reason,
			NoShow: ended.NoShow,
		}).Get(actx, &settled); err != nil {
			return LiveSessionResult{}, err
		}
		var consent ConsentTriggerResult
		if err := workflow.ExecuteActivity(actx, ActivityTriggerRecordingConsent, SessionRef{
			TenantScope: input.TenantID, SessionID: input.SessionID,
			BookingID: input.BookingID, FiredAt: workflow.Now(ctx),
		}).Get(actx, &consent); err != nil {
			return LiveSessionResult{}, err
		}
		result.ConsentTriggered = consent.Triggered
		return result, nil
	}

	for {
		var signals []signalEvent
		var fired []*liveTimer
		selector := workflow.NewSelector(ctx)
		receive := func(ch workflow.ReceiveChannel, kind string) {
			selector.AddReceive(ch, func(c workflow.ReceiveChannel, _ bool) {
				var sig LiveSessionSignal
				c.Receive(ctx, &sig)
				signals = append(signals, signalEvent{kind: kind, sig: sig})
			})
		}
		receive(joinedCh, SignalSessionJoined)
		receive(leftCh, SignalSessionLeft)
		receive(endedCh, SignalSessionEnded)
		for _, timer := range []*liveTimer{noShow, slotEnd, grace} {
			if timer == nil {
				continue
			}
			t := timer
			selector.AddFuture(t.future, func(workflow.Future) {
				fired = append(fired, t)
			})
		}
		selector.Select(ctx)

		// Drain anything queued behind the branch that woke us. A replayed
		// signal is processed once and then ignored by the re-read.
		drain := func(ch workflow.ReceiveChannel, kind string) {
			for {
				var sig LiveSessionSignal
				if !ch.ReceiveAsync(&sig) {
					return
				}
				signals = append(signals, signalEvent{kind: kind, sig: sig})
			}
		}
		drain(joinedCh, SignalSessionJoined)
		drain(leftCh, SignalSessionLeft)
		drain(endedCh, SignalSessionEnded)

		for _, event := range signals {
			sig := event.sig
			// A cancellation carrier has only opaque tenant/booking ids: the
			// closed payload carries no status and no participant id to add
			// (ADR-051 D6). Every other signal still needs one participant
			// id that the authoritative row can verify.
			cancelCarrier := event.kind == SignalSessionEnded && sig.ParticipantID == ""
			if sig.TenantScope != input.TenantID || sig.SessionID != input.SessionID ||
				sig.BookingID != input.BookingID || sig.ParticipantID == "" && !cancelCarrier {
				result.IgnoredSignals++
				logger.Info("ignored a foreign or malformed live session signal", "session_id", input.SessionID)
				continue
			}
			participants := []string{sig.ParticipantID}
			if cancelCarrier {
				participants = nil
			}
			var state SessionSnapshot
			err := workflow.ExecuteActivity(actx, ActivityLoadSessionState, LoadSessionStateInput{
				Start: input, ParticipantIDs: participants,
				ObservedSlotStart: bookingRow.SlotStart, ObservedSlotEnd: bookingRow.SlotEnd,
			}).Get(actx, &state)
			if err != nil {
				return LiveSessionResult{}, err
			}
			// The re-read is the authority for both the participant and the
			// status. A cancelled booking ends via the existing end signal
			// with end_reason=cancelled; it cancels every timer and arms
			// none, and a stale slot cannot trigger a money write.
			if state.BookingCancelled() {
				bookingRow.SlotStart, bookingRow.SlotEnd = state.SlotStart, state.SlotEnd
				done, err := endAndSettle(EndReasonCancelled,
					mustTimerID(input.TenantID, input.SessionID, TimerSuffixGrace))
				if err != nil {
					return LiveSessionResult{}, err
				}
				return done, nil
			}
			if cancelCarrier {
				// Without a cancelled authoritative row this is not an
				// end: the carrier supplies no participant to verify.
				result.IgnoredSignals++
				continue
			}
			// A forged or replayed id that is not on the authoritative
			// booking row changes NOTHING.
			if len(state.VerifiedParticipants) != 1 || state.VerifiedParticipants[0] != sig.ParticipantID {
				result.IgnoredSignals++
				logger.Info("ignored an unverified signal participant", "session_id", input.SessionID)
				continue
			}
			if state.BookingChanged {
				if err := reArmFrom(bookingRow.withSlot(state.SlotStart, state.SlotEnd)); err != nil {
					return LiveSessionResult{}, err
				}
			}
			switch event.kind {
			case SignalSessionJoined:
				if !joined[sig.ParticipantID] {
					joined[sig.ParticipantID] = true
					result.Joined++
				}
				present[sig.ParticipantID] = true
				if !markLiveDone {
					var live SessionSnapshot
					if err := workflow.ExecuteActivity(actx, ActivityMarkLive, SessionRef{
						TenantScope: input.TenantID, SessionID: input.SessionID,
						BookingID: input.BookingID, FiredAt: workflow.Now(ctx),
					}).Get(actx, &live); err != nil {
						return LiveSessionResult{}, err
					}
					markLiveDone = true
					result.Status = live.Status
				}
				if len(joined) >= 2 && noShow != nil {
					// Case (d): with both verified parties present the
					// no-show branch is unreachable; its timer is removed.
					noShow.cancel()
					noShow = nil
				}
				if grace != nil {
					grace.cancel()
					grace = nil
				}
			case SignalSessionLeft:
				delete(present, sig.ParticipantID)
				if len(present) == 0 && grace == nil {
					graceCtx, cancel := workflow.WithCancel(ctx)
					grace = &liveTimer{
						kind: TimerSuffixGrace, ctx: graceCtx, cancel: cancel,
						id:    mustTimerID(input.TenantID, input.SessionID, TimerSuffixGrace),
						delay: bookingRow.GracePeriod, gen: gen,
					}
					now := workflow.Now(ctx)
					grace.future = workflow.NewTimerWithOptions(graceCtx,
						delayTo(now, now.Add(grace.delay)), workflow.TimerOptions{Summary: grace.id})
				}
			case SignalSessionEnded:
				done, err := endAndSettle(EndReasonCompleted,
					mustTimerID(input.TenantID, input.SessionID, TimerSuffixGrace))
				if err != nil {
					return LiveSessionResult{}, err
				}
				return done, nil
			}
		}

		for _, timer := range fired {
			if timer.gen != gen || timer.kind == TimerSuffixGrace && timer != grace {
				continue // cancelled or superseded by a re-arm
			}
			switch timer.kind {
			case TimerSuffixNoShow:
				var state SessionSnapshot
				if err := workflow.ExecuteActivity(actx, ActivityLoadSessionState, LoadSessionStateInput{
					Start: input, ParticipantIDs: []string{
						firstMatching(joined, bookingRow.ProviderID),
						firstMatching(joined, bookingRow.ConsumerID),
					},
					ObservedSlotStart: bookingRow.SlotStart, ObservedSlotEnd: bookingRow.SlotEnd,
				}).Get(actx, &state); err != nil {
					return LiveSessionResult{}, err
				}
				if state.BookingCancelled() {
					bookingRow.SlotStart, bookingRow.SlotEnd = state.SlotStart, state.SlotEnd
					done, err := endAndSettle(EndReasonCancelled, timer.id)
					if err != nil {
						return LiveSessionResult{}, err
					}
					return done, nil
				}
				if state.BookingChanged {
					if err := reArmFrom(bookingRow.withSlot(state.SlotStart, state.SlotEnd)); err != nil {
						return LiveSessionResult{}, err
					}
					continue
				}
				providerJoined := containsVerified(state.VerifiedParticipants, bookingRow.ProviderID)
				consumerJoined := containsVerified(state.VerifiedParticipants, bookingRow.ConsumerID)
				if providerJoined && consumerJoined {
					// Both parties joined: no no-show branch at all.
					noShow = nil
					continue
				}
				done, err := endAndSettle(EndReasonNoShow, timer.id)
				if err != nil {
					return LiveSessionResult{}, err
				}
				return done, nil

			case TimerSuffixSlotEnd:
				var fresh BookingSnapshot
				if err := workflow.ExecuteActivity(actx, ActivityLoadBooking, input).Get(actx, &fresh); err != nil {
					return LiveSessionResult{}, err
				}
				if err := fresh.Validate(); err != nil {
					return LiveSessionResult{}, ErrBookingReadUnavailable
				}
				if fresh.Cancelled() {
					bookingRow = fresh
					done, err := endAndSettle(EndReasonCancelled, timer.id)
					if err != nil {
						return LiveSessionResult{}, err
					}
					return done, nil
				}
				if !bookingRow.SameSlot(fresh) {
					// The old timer observed a superseded slot. Re-arm from
					// the re-read row: no end and no money on a stale firing.
					// A re-read slot that has already passed is enforced
					// against workflow.Now(), not the old slot: it ends at
					// the authoritative deadline without a stale write.
					if !workflow.Now(ctx).Before(fresh.SlotEnd) {
						bookingRow = fresh
						done, err := endAndSettle(EndReasonTimeout, timer.id)
						if err != nil {
							return LiveSessionResult{}, err
						}
						return done, nil
					}
					if err := reArmFrom(fresh); err != nil {
						return LiveSessionResult{}, err
					}
					continue
				}
				done, err := endAndSettle(EndReasonTimeout, timer.id)
				if err != nil {
					return LiveSessionResult{}, err
				}
				return done, nil

			case TimerSuffixGrace:
				var fresh BookingSnapshot
				if err := workflow.ExecuteActivity(actx, ActivityLoadBooking, input).Get(actx, &fresh); err != nil {
					return LiveSessionResult{}, err
				}
				if err := fresh.Validate(); err != nil {
					return LiveSessionResult{}, ErrBookingReadUnavailable
				}
				if fresh.Cancelled() {
					bookingRow = fresh
					done, err := endAndSettle(EndReasonCancelled, timer.id)
					if err != nil {
						return LiveSessionResult{}, err
					}
					return done, nil
				}
				if !bookingRow.SameSlot(fresh) {
					if err := reArmFrom(fresh); err != nil {
						return LiveSessionResult{}, err
					}
					grace = nil
					continue
				}
				grace = nil
				if len(present) != 0 {
					continue // a rejoin during grace cancelled the teardown
				}
				done, err := endAndSettle(EndReasonCompleted, timer.id)
				if err != nil {
					return LiveSessionResult{}, err
				}
				return done, nil
			}
		}
	}
}

func containsVerified(ids []string, id string) bool {
	if id == "" {
		return false
	}
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}

func firstMatching(joined map[string]bool, id string) string {
	if id != "" && joined[id] {
		return id
	}
	return ""
}

func (b BookingSnapshot) withSlot(start, end time.Time) BookingSnapshot {
	b.SlotStart, b.SlotEnd = start, end
	return b
}

func mustTimerID(tenantScope, sessionID, suffix string) string {
	id, err := LiveSessionTimerID(tenantScope, sessionID, suffix)
	if err != nil {
		return ""
	}
	return id
}

// activityError is the workflow-side error shaper. A domain refusal that
// cannot succeed on retry crosses as a non-retryable ApplicationError while
// keeping the original sentinel in its cause chain.
func activityError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, ErrMissingUniqueCarrier),
		errors.Is(err, ErrStaleBookingObservation),
		errors.Is(err, ErrSessionNotFound),
		errors.Is(err, ErrParticipantNotOnBooking),
		errors.Is(err, ErrNoShowRefundAmountMismatch),
		errors.Is(err, ErrSessionIDMismatch),
		errors.Is(err, ErrSettlementUnavailable),
		errors.Is(err, ErrEventSinkUnavailable),
		errors.Is(err, ErrBookingReadUnavailable),
		errors.Is(err, ErrSessionStoreUnavailable):
		return temporal.NewNonRetryableApplicationError(err.Error(), "live-session-refused", err)
	default:
		return err
	}
}
