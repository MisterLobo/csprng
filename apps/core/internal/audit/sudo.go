// Sudo grant/deny audit events (TKT-227) on the TKT-126 sink.
//
// Namespace: sudo.*. Every sudo step-up decision emits exactly one
// signed event through AuditLogger (logger.go:239) — never a parallel
// audit path, never direct table writes.
//
// Actions:
//   - sudo.step_up.granted — a step-up ceremony verified and a grant
//     minted. Metadata carries arm + tier + sudo_expires_at.
//   - sudo.step_up.denied — a step-up attempt refused (expired, wrong
//     credential, rate-limited, CSRF mismatch). Metadata carries the
//     same three keys; failure_reason is ALWAYS the generic
//     SudoGenericDenyReason.
//   - sudo.access.denied — a Tier-2/Tier-3 operation refused for lack
//     of a valid grant. Same generic reason.
//
// Oracle discipline (binding): the deny emitters take NO reason
// parameter at all — there is no call shape that can express "expired"
// vs "wrong-credential", so a deny row cannot leak which one fired.
// Expired vs wrong-credential are indistinguishable by construction.
//
// Never-list (binding): no key bytes, no PII, no wrapped DEKs. Metadata
// is built internally from closed vocabularies (arm, tier) plus the
// expiry timestamp — callers supply no free-form keys or values, so
// nothing caller-influenced can smuggle key material into a row. Actor
// IDs must be server-derived fingerprints (opaque session fingerprint
// or the booking actor hash); email-shaped actor/resource ids are
// refused. Resource id is the opaque session fingerprint, never the
// stable user id.
package audit

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Sudo audit actions (namespace sudo.*).
const (
	ActionSudoGranted      = "sudo.step_up.granted"
	ActionSudoDenied       = "sudo.step_up.denied"
	ActionSudoAccessDenied = "sudo.access.denied"
)

// SudoGenericDenyReason is the ONLY failure_reason ever carried on a
// sudo deny row. Specific causes (expired, wrong credential,
// tampered, rate-limited, CSRF mismatch) are never recorded.
const SudoGenericDenyReason = "step-up-required"

// Closed sudo vocabularies (mirrors authz arms/tiers by VALUE, not by
// import — audit stays free of the authz dependency, cf. maxSubLen).
var sudoArms = map[string]struct{}{
	"opaque-relogin": {},
	"passkey-prf":    {},
}

var sudoTiers = map[string]struct{}{
	"tier-1": {},
	"tier-2": {},
	"tier-3": {},
}

// SudoEventParams is the validated input to the sudo emitters. Arm
// and Tier are closed vocabularies; SudoExpiresAt is the grant expiry
// (grants) or the window expiry the attempt fell under (denies — the
// timestamp of the window, never a cause). SessionFP is the opaque
// session fingerprint (resource id + session correlation).
type SudoEventParams struct {
	Arm           string
	Tier          string
	SudoExpiresAt time.Time
	SessionFP     string
}

// validateSudoParams enforces the closed shape before any Log call — a
// violation emits nothing (no partial write).
func validateSudoParams(p SudoEventParams) error {
	if _, ok := sudoArms[p.Arm]; !ok {
		return fmt.Errorf("audit: sudo event arm %q is not a decided ceremony arm", p.Arm)
	}
	if _, ok := sudoTiers[p.Tier]; !ok {
		return fmt.Errorf("audit: sudo event tier %q is not a decided tier", p.Tier)
	}
	if p.SudoExpiresAt.IsZero() {
		return fmt.Errorf("audit: sudo event requires a sudo expiry")
	}
	if strings.TrimSpace(p.SessionFP) == "" {
		return fmt.Errorf("audit: sudo event requires an opaque session fingerprint")
	}
	if strings.Contains(p.SessionFP, "@") {
		return fmt.Errorf("audit: sudo session fingerprint must be opaque, never email-shaped")
	}
	return nil
}

// validateSudoActor refuses empty or email-shaped actor ids: sudo
// actors are server-derived fingerprints (hashes), never raw identity.
func validateSudoActor(actor Actor) error {
	if strings.TrimSpace(actor.ID) == "" {
		return fmt.Errorf("audit: sudo event requires a server-derived actor fingerprint")
	}
	if strings.Contains(actor.ID, "@") {
		return fmt.Errorf("audit: sudo actor id must be a fingerprint, never email-shaped")
	}
	return nil
}

// sudoMetadata builds the closed metadata triple. The ONLY keys ever
// carried on sudo rows: arm, tier, sudo_expires_at. No caller keys,
// no free text, no key material surface.
func sudoMetadata(p SudoEventParams) map[string]interface{} {
	return map[string]interface{}{
		"arm":             p.Arm,
		"tier":            p.Tier,
		"sudo_expires_at": p.SudoExpiresAt.UTC().Format(time.RFC3339),
	}
}

// EmitSudoGranted emits one sudo.step_up.granted event (outcome=success)
// for a verified step-up ceremony.
func EmitSudoGranted(ctx context.Context, logger AuditLogger, actor Actor, p SudoEventParams) error {
	if logger == nil {
		return fmt.Errorf("audit: EmitSudoGranted requires a non-nil AuditLogger")
	}
	if err := validateSudoParams(p); err != nil {
		return err
	}
	if strings.TrimSpace(actor.ID) == "" {
		return fmt.Errorf("audit: sudo grant requires a server-derived actor fingerprint")
	}
	if err := validateSudoActor(actor); err != nil {
		return err
	}
	return logger.Log(ctx, ActionSudoGranted, actor,
		Resource{Type: "sudo", ID: p.SessionFP},
		WithOutcome("success"), WithMetadata(sudoMetadata(p)))
}

// EmitSudoDenied emits one sudo.step_up.denied event (outcome=denied)
// for a refused step-up attempt. The reason is ALWAYS generic —
// callers cannot express a specific cause, so none can leak.
func EmitSudoDenied(ctx context.Context, logger AuditLogger, actor Actor, p SudoEventParams) error {
	if logger == nil {
		return fmt.Errorf("audit: EmitSudoDenied requires a non-nil AuditLogger")
	}
	if err := validateSudoParams(p); err != nil {
		return err
	}
	if err := validateSudoActor(actor); err != nil {
		return err
	}
	return logger.Log(ctx, ActionSudoDenied, actor,
		Resource{Type: "sudo", ID: p.SessionFP},
		WithOutcome("denied"), WithFailureReason(SudoGenericDenyReason),
		WithMetadata(sudoMetadata(p)))
}

// EmitSudoAccessDenied emits one sudo.access.denied event
// (outcome=denied) for a Tier-2/Tier-3 operation refused for lack of a
// valid grant. Same generic reason: the row never says whether the
// grant was missing, expired, tampered, or consumed.
func EmitSudoAccessDenied(ctx context.Context, logger AuditLogger, actor Actor, p SudoEventParams) error {
	if logger == nil {
		return fmt.Errorf("audit: EmitSudoAccessDenied requires a non-nil AuditLogger")
	}
	if err := validateSudoParams(p); err != nil {
		return err
	}
	if err := validateSudoActor(actor); err != nil {
		return err
	}
	return logger.Log(ctx, ActionSudoAccessDenied, actor,
		Resource{Type: "sudo", ID: p.SessionFP},
		WithOutcome("denied"), WithFailureReason(SudoGenericDenyReason),
		WithMetadata(sudoMetadata(p)))
}
