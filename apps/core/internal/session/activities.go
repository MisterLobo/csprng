package session

import (
	"context"

	"github.com/csprng/core/internal/authz"

	"go.temporal.io/sdk/temporal"
)

// LiveSessionActivities binds the domain layer to the workflow. The
// workflow never holds a LiveSessionService, so it cannot reach a store or
// a money port except through a recorded activity. A worker registers this
// value's methods by the ActivityNamePrefix; a test registers the same value
// against the in-process Temporal test environment.
type LiveSessionActivities struct {
	Service *LiveSessionService
}

func (a *LiveSessionActivities) ready() (*LiveSessionService, error) {
	if a == nil || a.Service == nil {
		return nil, temporal.NewNonRetryableApplicationError(
			"live session service is not configured", "live-session-unavailable",
			ErrSessionStoreUnavailable)
	}
	return a.Service, nil
}

func tenantCtx(in LiveSessionStartInput) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{TenantID: in.TenantID})
}

// CheckIdempotency implements ActivityLiveSessionCheckIdempotency.
func (a *LiveSessionActivities) CheckIdempotency(ctx context.Context, in LiveSessionStartInput) (IdempotencyOutcome, error) {
	svc, err := a.ready()
	if err != nil {
		return IdempotencyOutcome{}, err
	}
	out, err := svc.CheckIdempotency(tenantCtx(in), in)
	return out, activityError(err)
}

// LoadBooking implements ActivityLiveSessionLoadBooking — the tenant-scoped
// authoritative booking read (AC22).
func (a *LiveSessionActivities) LoadBooking(ctx context.Context, in LiveSessionStartInput) (BookingSnapshot, error) {
	svc, err := a.ready()
	if err != nil {
		return BookingSnapshot{}, err
	}
	out, err := svc.LoadBooking(tenantCtx(in), in)
	return out, activityError(err)
}

// CreateSession implements ActivityLiveSessionCreateSession.
func (a *LiveSessionActivities) CreateSession(ctx context.Context, in CreateSessionInput) (SessionSnapshot, error) {
	svc, err := a.ready()
	if err != nil {
		return SessionSnapshot{}, err
	}
	out, err := svc.CreateSession(tenantCtx(in.Start), in)
	return out, activityError(err)
}

// MarkLive implements ActivityLiveSessionMarkLive.
func (a *LiveSessionActivities) MarkLive(ctx context.Context, ref SessionRef) (SessionSnapshot, error) {
	svc, err := a.ready()
	if err != nil {
		return SessionSnapshot{}, err
	}
	out, err := svc.MarkLive(tenantCtx(LiveSessionStartInput{
		TenantID: ref.TenantScope, BookingID: ref.BookingID, SessionID: ref.SessionID,
	}), ref)
	return out, activityError(err)
}

// LoadSessionState implements ActivityLiveSessionLoadSessionState — the
// signal re-verification boundary (AC32).
func (a *LiveSessionActivities) LoadSessionState(ctx context.Context, in LoadSessionStateInput) (SessionSnapshot, error) {
	svc, err := a.ready()
	if err != nil {
		return SessionSnapshot{}, err
	}
	out, err := svc.LoadSessionState(tenantCtx(in.Start), in)
	return out, activityError(err)
}

// EndSession implements ActivityLiveSessionEndSession.
func (a *LiveSessionActivities) EndSession(ctx context.Context, in EndSessionInput) (SessionSnapshot, error) {
	svc, err := a.ready()
	if err != nil {
		return SessionSnapshot{}, err
	}
	out, err := svc.EndSession(tenantCtx(in.Start), in)
	return out, activityError(err)
}

// SettleSession implements ActivityLiveSessionSettleSession — trigger only.
func (a *LiveSessionActivities) SettleSession(ctx context.Context, in SettleSessionInput) (SettleResult, error) {
	svc, err := a.ready()
	if err != nil {
		return SettleResult{}, err
	}
	out, err := svc.SettleSession(tenantCtx(in.Start), in)
	return out, activityError(err)
}

// TriggerRecordingConsent implements ActivityLiveSessionTriggerRecordingConsent.
func (a *LiveSessionActivities) TriggerRecordingConsent(ctx context.Context, ref SessionRef) (ConsentTriggerResult, error) {
	svc, err := a.ready()
	if err != nil {
		return ConsentTriggerResult{}, err
	}
	out, err := svc.TriggerRecordingConsent(tenantCtx(LiveSessionStartInput{
		TenantID: ref.TenantScope, BookingID: ref.BookingID, SessionID: ref.SessionID,
	}), ref)
	return out, activityError(err)
}
