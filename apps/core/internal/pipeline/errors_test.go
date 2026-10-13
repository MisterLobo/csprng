package pipeline

import (
	"errors"
	"testing"
)

// assertStageError asserts the full envelope contract for one failed
// invocation: the error IS a *StageError, it names the expected stage and
// code, and its cause is reachable with errors.Is.
//
// It lives here rather than in the suite file so every assertion of this
// shape in the package reads identically, and so the envelope's contract
// has one statement rather than one per call site.
func assertStageError(t *testing.T, err error, wantStage Stage, wantCode Code, wantCause error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a %s/%s error, got nil", wantStage, wantCode)
	}
	var se *StageError
	if !errors.As(err, &se) {
		t.Fatalf("error is not a *StageError: %v", err)
	}
	if se.Stage != wantStage {
		t.Fatalf("stage = %q, want %q (error: %v)", se.Stage, wantStage, err)
	}
	if se.Code != wantCode {
		t.Fatalf("code = %q, want %q (error: %v)", se.Code, wantCode, err)
	}
	if wantCause != nil && !errors.Is(err, wantCause) {
		t.Fatalf("cause %v is not reachable from %v", wantCause, err)
	}
}
