package catalogprovision

import "strings"

// ConstructionMode is the construction-mode class resolved BEFORE any
// custody construction (ADR-012e security fold, A1 — inherited
// obligation): prod-class ⇒ prod posture (dev flag inert, never
// consulted; Transit always); dev posture only via an explicit dev
// opt-in; anything ambiguous or missing refuses by class.
type ConstructionMode string

const (
	ModeProd ConstructionMode = "prod-class"
	ModeDev  ConstructionMode = "dev"
)

// ModeInput carries the detection signals.
type ModeInput struct {
	Env         string // config ENV
	AppEnv      string // APP_ENV (WireStripe's signal)
	ReleaseMode bool   // explicit --release-mode flag
}

func isProdToken(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "prod", "production", "staging":
		return true
	default:
		// fail-closed: anything prod-lean that is none of the ruled
		// tokens is handled by the ambiguous branch in DetectMode.
		return false
	}
}

func isDevToken(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "development", "dev", "test", "local":
		return true
	default:
		return false
	}
}

func isMissingToken(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "unset", "none", "null":
		return true
	default:
		return false
	}
}

// DetectMode resolves the construction mode fail-closed. Detection is
// strictest-signal-wins across ENV and APP_ENV: a prod signal in
// either wins, unconditionally — dev never wins against a prod signal.
// The dev posture requires BOTH signals to be explicitly dev-class; one
// missing signal is an unambiguously-missing refusal, never a guess.
// Anything else is ambiguous and refuses.
//
// An explicitly-passed --release-mode is prod posture everywhere, even
// in a dev-labelled environment.
func DetectMode(in ModeInput) (ConstructionMode, error) {
	if in.ReleaseMode || isProdToken(in.Env) || isProdToken(in.AppEnv) {
		return ModeProd, nil
	}
	if isMissingToken(in.Env) || isMissingToken(in.AppEnv) {
		return "", failClass(ClassModeMissing)
	}
	if isDevToken(in.Env) && isDevToken(in.AppEnv) {
		return ModeDev, nil
	}
	return "", failClass(ClassModeAmbiguous)
}
