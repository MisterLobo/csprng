package server

// TKT-409 slice 1 — DEBUG=1 dev-only raw-cause logging for the seven named
// IssueSessionTicket refusal branches, plus a global fail-closed production
// boot gate. This file deliberately adds no env name, no config field, and
// no CLI flag: the only gate is the existing cfg.Debug seam (config.go).
//
// Contract (R1-R5, R17-R22):
//   - authLogDebug is nil-safe and emits at Debug level only, and only when
//     configureDebugLogging latched cfg.Debug=true at boot.
//   - Emitted field names are a CLOSED allowlist; authLogDebug drops any
//     field whose key is outside it, so a new call site cannot smuggle a
//     secret-bearing field past review by accident.
//   - The branch token is one of seven pinned values. Identity is always
//     authz.TokenFingerprint(raw); a raw bearer/JWT string is never a field.
//   - The decoded claim map is logged verbatim ONLY as the structured
//     `claims` field (user ruling 2026-11-27). The serialized JWT, its
//     signature segment, headers, secrets and credentials are never logged.
//   - Every DEBUG refusal record carries exactly one structured `stack`
//     field (R23), with the top frame at the calling refusal site. It is
//     DEBUG-only: the always-on redacted WARN never carries it.
//   - DEBUG=1 in a production environment is FATAL at boot, before any
//     listener, relay or consumer starts (debugBootRefusalReason gate).

import (
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/golang-jwt/jwt/v5"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
)

// debugLoggingEnabled is latched exactly once at boot by
// configureDebugLogging and never mutated afterwards in production. Tests
// in debug_logging_test.go change it only through a t.Cleanup-scoped setter.
var debugLoggingEnabled bool

// debugFieldAllowlist is the closed set of field names authLogDebug will
// emit. Anything else is dropped, fail-closed. The DEBUG-only `stack` field
// (R23) lives here too; it is generated inside authLogDebug, never accepted
// from a call site. The always-on redacted WARN has its own, narrower
// contract (outcome/request_id/presence booleans) and does not pass through
// this helper — in particular it never carries `stack`.
var debugFieldAllowlist = map[string]bool{
	"branch":                  true,
	"cause":                   true,
	"grpc_code":               true,
	"tenant_metadata_present": true,
	"tenant_match":            true,
	"fingerprint":             true,
	"claims":                  true,
	"stack":                   true,
}

// The closed branch-token vocabulary. Each named IssueSessionTicket
// refusal branch uses exactly one of these; no free-form branch string.
const (
	debugBranchTokenDenied     = "token_denied"
	debugBranchIssuerUntrusted = "issuer_untrusted"
	debugBranchRolesInvalid    = "roles_invalid"
	debugBranchTenantAbsent    = "tenant_absent"
	debugBranchTenantMismatch  = "tenant_mismatch"
	debugBranchSecretMissing   = "secret_missing"
	debugBranchMintFailed      = "mint_failed"
)

// debugBranchTokens is the closed token set, used by the redaction fixture
// to assert that a refusal emitted a pinned token and nothing else.
var debugBranchTokens = map[string]bool{
	debugBranchTokenDenied:     true,
	debugBranchIssuerUntrusted: true,
	debugBranchRolesInvalid:    true,
	debugBranchTenantAbsent:    true,
	debugBranchTenantMismatch:  true,
	debugBranchSecretMissing:   true,
	debugBranchMintFailed:      true,
}

// configureDebugLogging latches the single DEBUG gate from cfg.Debug at
// boot. It is called before any listener, relay or consumer starts. A nil
// cfg fails closed (DEBUG off).
func configureDebugLogging(cfg *config.Config) {
	debugLoggingEnabled = cfg != nil && cfg.Debug
}

// authLogDebug emits one DEBUG record when the gate is on and the package
// logger is non-nil; otherwise it is a no-op. Field names outside the
// closed allowlist are dropped before they reach the logger. Every emitted
// record gains exactly one `stack` field generated here, never from a call
// site, with the caller skip set so the top frame is the refusal branch.
func authLogDebug(msg string, fields ...zap.Field) {
	if !debugLoggingEnabled || log == nil {
		return
	}
	allowed := make([]zap.Field, 0, len(fields)+1)
	for _, field := range fields {
		// The stack field is owned by this helper: a call site may not
		// inject one (nor a second one alongside the generated field).
		if field.Key == "stack" || !debugFieldAllowlist[field.Key] {
			continue
		}
		allowed = append(allowed, field)
	}
	// zap.Stack("stack") is zap.StackSkip("stack", 1) in zap v1.28: the
	// skip removes the constructor's own frame. Calling StackSkip directly
	// with that same skip removes THIS helper's frame, so the top stack
	// frame is the caller — the refusal site in auth_grpc_join_ticket.go.
	allowed = append(allowed, zap.StackSkip("stack", 1))
	log.Debug(msg, allowed...)
}

// debugBootRefusalReason returns a distinct, non-empty reason only when
// DEBUG is enabled in a production environment. It is a pure function of
// cfg, so the boot gate can be exercised without starting a service.
func debugBootRefusalReason(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	if cfg.Debug && isProductionEnvironment(cfg.Env) {
		return "DEBUG=1 is forbidden in a production environment"
	}
	return ""
}

// debugBootFatal is the injectable fatal seam for the global boot gate.
// Production uses the default (log.Fatal, which exits); hermetic fixtures
// replace it with a recorder so they can prove no service starts.
var debugBootFatal = func(msg string, fields ...zap.Field) {
	log.Fatal(msg, fields...)
}

// debugDecodedClaims returns the DECODED JWT payload map verbatim — the
// claim key/value pairs themselves — for the DEBUG `claims` field. It uses
// ParseUnverified only to read the payload for diagnosis: the token's
// signature is verified separately by authz.ValidateClaims before any
// decision is made, and this helper never returns the serialized JWT, its
// signature segment, or any header value. An unparseable or empty token
// yields nil, so no `claims` field is emitted for it (fail closed).
func debugDecodedClaims(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	tok, _, err := jwt.NewParser().ParseUnverified(raw, jwt.MapClaims{})
	if err != nil || tok == nil {
		return nil
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok || len(claims) == 0 {
		return nil
	}
	return map[string]any(claims)
}

// debugRefusalFields composes the common fields of every join-ticket
// refusal DEBUG record: the pinned branch token, the log-safe token
// fingerprint, the caller's branch-specific fields, and the verbatim
// decoded claim map. Keeping this composition in one place means each
// handler branch only chooses its token and its own fields.
func debugRefusalFields(branch, raw string, branchFields ...zap.Field) []zap.Field {
	fields := []zap.Field{
		zap.String("branch", branch),
		zap.String("fingerprint", authz.TokenFingerprint(raw)),
	}
	fields = append(fields, branchFields...)
	fields = append(fields, debugClaimFields(raw)...)
	return fields
}

// debugClaimFields builds the structured decoded-claim-map field for a
// DEBUG refusal record. No field is produced when the payload cannot be
// decoded, so an adversarial non-JWT bearer cannot inject arbitrary text.
func debugClaimFields(raw string) []zap.Field {
	m := debugDecodedClaims(raw)
	if len(m) == 0 {
		return nil
	}
	return []zap.Field{zap.Any("claims", m)}
}

// debugCauseFields builds the raw-cause fields for a DEBUG refusal record
// that has an underlying error. The cause is the error's own text only;
// callers must never format request material into an error reaching here.
// The gRPC code is added only where a real status code exists.
func debugCauseFields(err error, code codes.Code) []zap.Field {
	if err == nil {
		return nil
	}
	fields := []zap.Field{zap.String("cause", err.Error())}
	if code != codes.Unknown {
		fields = append(fields, zap.String("grpc_code", code.String()))
	}
	return fields
}
