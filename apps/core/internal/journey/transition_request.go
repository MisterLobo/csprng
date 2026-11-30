// TKT-368g / ADR-049 D1/D3/D5, ADR-041 D6 — the request-path carrier driver.
//
// Every lifecycle transition leaves Service through this helper: encode an
// opaque envelope, enqueue/signal the carrier, and bound-poll its terminal
// class. It never writes tenants.status, never builds a workflow client and
// never guesses a state on timeout. Refusals are mapped to the frozen wire
// codes (409 invalid_transition for an unlisted edge; 503 transition_unavailable
// with the D6 recovery affordance for an engine-down or undecidable terminal).
package journey

import (
	"context"
	"errors"
	"fmt"
)

// routeTransition drives one edge through the lifecycle carrier. The returned
// transitionResult is the decoded opaque terminal envelope; a non-nil
// JourneyError is the wire failure to surface (HTTPStatus + frozen code).
func (s *Service) routeTransition(ctx context.Context, spec TransitionSpec) (transitionResult, *JourneyError) {
	var empty transitionResult
	carrier, err := s.lifecycleCarrier()
	if err != nil {
		return empty, unavailableRefusal(err)
	}
	envelope, err := EncodeTransitionCommand(spec)
	if err != nil {
		return empty, &JourneyError{
			Code: CodeTransitionUnavailable, Message: RecoveryAffordance, HTTPStatus: 503,
		}
	}

	pollCtx := ctx
	if s.Cfg.TransitionPollTimeout > 0 {
		var cancel context.CancelFunc
		pollCtx, cancel = context.WithTimeout(ctx, s.Cfg.TransitionPollTimeout)
		defer cancel()
	}

	receipt, err := carrier.Enqueue(ctx, envelope)
	if err != nil {
		return empty, unavailableRefusal(err)
	}
	out, err := carrier.AwaitTerminal(pollCtx, receipt)
	if err != nil {
		return empty, unavailableRefusal(err)
	}
	result, err := DecodeTransitionResult(out)
	if err != nil {
		return empty, unavailableRefusal(err)
	}
	switch result.Verdict {
	case TerminalTransitioned:
		return result, nil
	case TerminalRefused:
		if result.Code == CodeInvalidTransition {
			return result, &JourneyError{
				Code: CodeInvalidTransition, Message: "cannot apply transition", HTTPStatus: 409,
			}
		}
		return result, unavailableRefusal(fmt.Errorf("journey: workflow refused: %s", result.Code))
	default:
		// An unknown terminal class is undecidable — remain in state, alert
		// through the workflow's refusal seam and refuse visibly.
		return empty, unavailableRefusal(fmt.Errorf("journey: undecidable terminal class %q", result.Verdict))
	}
}

// unavailableRefusal is the single fail-closed wire mapping for engine-down,
// poll timeout and undecidable terminals. All three collapse to one honest
// 503 affordance — no fabricated status, no silent retry (ADR-041 D6). A
// JourneyError already carrying a wire answer is passed through unchanged.
func unavailableRefusal(cause error) *JourneyError {
	var je *JourneyError
	if errors.As(cause, &je) {
		return je
	}
	return &JourneyError{
		Code: CodeTransitionUnavailable, Message: RecoveryAffordance, HTTPStatus: 503,
	}
}
