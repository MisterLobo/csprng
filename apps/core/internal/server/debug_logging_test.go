package server

// TKT-409 slice 1 — hermetic fixtures for the DEBUG=1 raw-cause tier and
// the always-on redacted tenant-denial WARN. Every fixture is top-level
// (no t.Run) so the AC capture-then-grep bars can key on one decisive
// `--- PASS: NAME` line. No database, service, port-forward, credential,
// or venue is touched: the in-package *zap.Logger observer seam is the
// only sink, mirroring booking_log_identity_test.go:70-72.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// debugSetGate flips the boot-latched DEBUG gate only for the life of one
// test. Production code never mutates it after configureDebugLogging.
func debugSetGate(t *testing.T, enabled bool) {
	t.Helper()
	prev := debugLoggingEnabled
	debugLoggingEnabled = enabled
	t.Cleanup(func() { debugLoggingEnabled = prev })
}

// debugObserver installs an observer logger at Debug level and restores the
// previous package logger at cleanup.
func debugObserver(t *testing.T) *observer.ObservedLogs {
	t.Helper()
	core, logs := observer.New(zap.DebugLevel)
	prev := log
	log = zap.New(core)
	t.Cleanup(func() { log = prev })
	return logs
}

// debugTestClaims builds a hermetic decoded claim map. Both `tenant` (the
// join-ticket wire key the raw-claims ruling names) and `tenant_id` (the
// authz.Claims wire key the validator reads) are present, so one fixture
// can both decode verbatim and reach the standing check.
func debugTestClaims(sub, tenant string, roles []string) jwt.MapClaims {
	now := time.Now()
	return jwt.MapClaims{
		"sub":       sub,
		"tenant":    tenant,
		"tenant_id": tenant,
		"roles":     roles,
		"aud":       []string{authTestCoreAudience},
		"iss":       authTestCoreIssuer,
		"exp":       now.Add(time.Hour).Unix(),
		"iat":       now.Unix(),
	}
}

// debugCraftJWT signs a hermetic token directly. A secret other than the
// fixture authority's secret exercises the token_denied branch while the
// payload stays decodable for the DEBUG claims field.
func debugCraftJWT(t *testing.T, claims jwt.MapClaims, secret string) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = authTestCoreKid
	raw, err := tok.SignedString([]byte(secret))
	require.NoError(t, err)
	return raw
}

// debugIncomingCtx builds an INCOMING gRPC context (the direction the
// handler reads) carrying the bearer, an optional request tenant and an
// optional request id.
func debugIncomingCtx(raw, tenant, requestID string) context.Context {
	pairs := []string{"authorization", "Bearer " + raw}
	if strings.TrimSpace(tenant) != "" {
		pairs = append(pairs, "x-tenant-id", tenant)
	}
	if strings.TrimSpace(requestID) != "" {
		pairs = append(pairs, "x-request-id", requestID)
	}
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(pairs...))
}

// debugRenderLogs renders every captured message and decoded field map as
// one string. Negative redaction assertions scan this string.
func debugRenderLogs(logs *observer.ObservedLogs) string {
	var sb strings.Builder
	for _, e := range logs.All() {
		sb.WriteString(e.Message)
		sb.WriteByte('\n')
		fmt.Fprintf(&sb, "%v\n", e.ContextMap())
	}
	return sb.String()
}

// debugFindEntry returns the first captured entry at the given level whose
// message contains needle, and fails when it is absent.
func debugFindEntry(t *testing.T, logs *observer.ObservedLogs, level zapcore.Level, needle string) observer.LoggedEntry {
	t.Helper()
	for _, e := range logs.FilterLevelExact(level).All() {
		if strings.Contains(e.Message, needle) {
			return e
		}
	}
	t.Fatalf("no %s entry containing %q", level, needle)
	return observer.LoggedEntry{}
}

// debugCountAt counts captured entries at a level whose message contains
// needle. It is used to pin "exactly one" WARN per denial.
func debugCountAt(logs *observer.ObservedLogs, level zapcore.Level, needle string) int {
	n := 0
	for _, e := range logs.FilterLevelExact(level).All() {
		if strings.Contains(e.Message, needle) {
			n++
		}
	}
	return n
}

// TestAuthLogDebugEmitsWhenEnabled — AC2. Gate on + observer => one DEBUG
// record with a pinned branch field.
func TestAuthLogDebugEmitsWhenEnabled(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)

	authLogDebug("auth grpc join ticket: probe enabled", zap.String("branch", debugBranchTokenDenied))

	all := logs.FilterLevelExact(zap.DebugLevel).All()
	require.Len(t, all, 1)
	require.Contains(t, all[0].Message, "probe enabled")
	require.Equal(t, debugBranchTokenDenied, all[0].ContextMap()["branch"])
	t.Logf("DEBUG enabled: one record emitted at Debug level, branch=%v", all[0].ContextMap()["branch"])
}

// TestAuthLogDebugSilentWhenDisabled — AC3. Gate off => zero records at
// every level, even with a live observer installed.
func TestAuthLogDebugSilentWhenDisabled(t *testing.T) {
	debugSetGate(t, false)
	logs := debugObserver(t)

	authLogDebug("auth grpc join ticket: probe disabled", zap.String("branch", debugBranchTokenDenied))
	authLogDebug("auth grpc join ticket: probe disabled again", zap.String("branch", debugBranchMintFailed))

	require.Len(t, logs.All(), 0)
	t.Log("DEBUG disabled: zero records captured")
}

// TestAuthLogDebugNilLoggerIsNoopInDev — AC4. Gate on but nil logger: no
// panic, no output, logger still nil afterwards.
func TestAuthLogDebugNilLoggerIsNoopInDev(t *testing.T) {
	debugSetGate(t, true)
	prev := log
	log = nil
	t.Cleanup(func() { log = prev })

	require.NotPanics(t, func() {
		authLogDebug("auth grpc join ticket: nil logger probe", zap.String("branch", debugBranchRolesInvalid))
	})
	require.Nil(t, log)
	t.Log("nil logger in dev: no panic, no output")
}

// TestJoinTicketTenantBranchLogsRawCauseInDebug — AC5. The previously
// silent tenant branch emits exactly one DEBUG record per refusal with the
// presence booleans in place of an error, and no Warn/Info record from the
// new tier.
func TestJoinTicketTenantBranchLogsRawCauseInDebug(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	// Absent request tenant.
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, ""), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
	e := debugFindEntry(t, logs, zap.DebugLevel, "tenant refusal")
	f := e.ContextMap()
	require.Equal(t, debugBranchTenantAbsent, f["branch"])
	require.Equal(t, false, f["tenant_metadata_present"])
	require.Equal(t, false, f["tenant_match"])
	require.Equal(t, authz.TokenFingerprint(raw), f["fingerprint"])
	require.NotContains(t, f, "cause")
	require.NotContains(t, f, "grpc_code")
	t.Logf("tenant_absent DEBUG: %v", f)

	// Mismatched request tenant.
	logs.TakeAll()
	resp, err = joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestOther), joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
	e = debugFindEntry(t, logs, zap.DebugLevel, "tenant refusal")
	f = e.ContextMap()
	require.Equal(t, debugBranchTenantMismatch, f["branch"])
	require.Equal(t, true, f["tenant_metadata_present"])
	require.Equal(t, false, f["tenant_match"])
	require.Equal(t, authz.TokenFingerprint(raw), f["fingerprint"])
	require.NotContains(t, f, "cause")
	require.NotContains(t, f, "grpc_code")
	t.Logf("tenant_mismatch DEBUG: %v", f)
}

// TestJoinTicketDebugLogsRedactSecretsAndPII — AC6. Adversarial bearer,
// signing-secret and participant-id sentinels drive the tenant refusal;
// the closed allowlist is scanned field by field. The verbatim decoded
// claim map is the one sanctioned carrier of claim values (R20).
func TestJoinTicketDebugLogsRedactSecretsAndPII(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)

	const piiSub = "participant-pii-sentinel@example.test"
	const secretSentinel = "signing-secret-sentinel-409"
	t.Setenv(joinTicketSecretEnv, secretSentinel)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	raw := debugCraftJWT(t, debugTestClaims(piiSub, joinTicketTestTenant, []string{"c.consumer"}), authTestCoreSecret)
	sig := strings.Split(raw, ".")
	require.Len(t, sig, 3)

	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, ""), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	// Every emitted field name is in the closed allowlist; no non-claims
	// field carries any sentinel.
	scanned := make([]string, 0, len(debugFieldAllowlist))
	for name := range debugFieldAllowlist {
		scanned = append(scanned, name)
	}
	for _, e := range logs.FilterLevelExact(zap.DebugLevel).All() {
		for key, value := range e.ContextMap() {
			require.True(t, debugFieldAllowlist[key], "unexpected DEBUG field %q", key)
			if key == "claims" {
				continue
			}
			text := fmt.Sprintf("%v", value)
			for _, sentinel := range []string{raw, sig[2], secretSentinel, piiSub, "Authorization", "Cookie", "Origin"} {
				require.NotContains(t, text, sentinel, "field %q leaked %q", key, sentinel)
			}
		}
	}
	// The serialized token and its signature never appear anywhere, even
	// in the claims field.
	all := debugRenderLogs(logs)
	require.NotContains(t, all, raw)
	require.NotContains(t, all, sig[2])
	t.Logf("allowlist scanned: %s", strings.Join(scanned, ","))
}

// TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug — AC7. The five
// non-tenant named branches. Reachable branches are driven through the
// RPC; the two defense-in-depth branches that the real validator cannot
// produce are asserted through the same field composer the handler uses.
func TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	// token_denied: signed under the wrong secret, payload still decodable.
	bad := debugCraftJWT(t, debugTestClaims(joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"}), "wrong-secret-409")
	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(bad, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
	f := debugFindEntry(t, logs, zap.DebugLevel, "token denied").ContextMap()
	require.Equal(t, debugBranchTokenDenied, f["branch"])
	require.NotEmpty(t, f["cause"])
	require.Equal(t, codes.Unauthenticated.String(), f["grpc_code"])
	require.Equal(t, authz.TokenFingerprint(bad), f["fingerprint"])
	t.Logf("token_denied DEBUG: %v", f)

	// issuer_untrusted: trusted signature, issuer outside the allowlist.
	logs.TakeAll()
	claims := debugTestClaims(joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	claims["iss"] = "untrusted-issuer-409"
	untrusted := debugCraftJWT(t, claims, authTestCoreSecret)
	resp, err = joinTicketCall(t, srv, joinTicketTestCtx(untrusted, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
	f = debugFindEntry(t, logs, zap.DebugLevel, "untrusted issuer").ContextMap()
	require.Equal(t, debugBranchIssuerUntrusted, f["branch"])
	require.Equal(t, authz.TokenFingerprint(untrusted), f["fingerprint"])
	require.NotContains(t, f, "cause")
	t.Logf("issuer_untrusted DEBUG: %v", f)

	// secret_missing: no default secret, match operand still refuses.
	logs.TakeAll()
	t.Setenv(joinTicketSecretEnv, "")
	good := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	resp, err = joinTicketCall(t, srv, joinTicketTestCtx(good, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	require.Error(t, err)
	f = debugFindEntry(t, logs, zap.DebugLevel, "signing secret not configured").ContextMap()
	require.Equal(t, debugBranchSecretMissing, f["branch"])
	t.Logf("secret_missing DEBUG: %v", f)

	// roles_invalid and mint_failed are defense-in-depth branches: the
	// real validator rejects bad roles before the handler and HS256
	// signing cannot fail with a non-empty key. Assert their pinned tokens
	// and raw-cause fields through the exact composer the branches call.
	logs.TakeAll()
	mintErr := errors.New("hmac: signing key unavailable")
	authLogDebug("auth grpc join ticket: roles invalid", debugRefusalFields(debugBranchRolesInvalid, good)...)
	authLogDebug("auth grpc join ticket: mint failed", debugRefusalFields(debugBranchMintFailed, good, debugCauseFields(mintErr, codes.Unavailable)...)...)
	entries := logs.FilterLevelExact(zap.DebugLevel).All()
	require.Len(t, entries, 2)
	require.Equal(t, debugBranchRolesInvalid, entries[0].ContextMap()["branch"])
	require.Equal(t, debugBranchMintFailed, entries[1].ContextMap()["branch"])
	require.Equal(t, mintErr.Error(), entries[1].ContextMap()["cause"])
	require.Equal(t, codes.Unavailable.String(), entries[1].ContextMap()["grpc_code"])
	require.True(t, debugBranchTokens[debugBranchRolesInvalid])
	require.True(t, debugBranchTokens[debugBranchMintFailed])
	t.Logf("roles_invalid/mint_failed DEBUG tokens: %s / %s", debugBranchRolesInvalid, debugBranchMintFailed)
}

// TestDebugBootRefusalReasonProdDebugFailsClosed — AC8. Pure reason
// matrix: only DEBUG-on in prod/production/staging yields a reason.
func TestDebugBootRefusalReasonProdDebugFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		debug bool
		env   string
		want  bool
	}{
		{true, "prod", true},
		{true, "production", true},
		{true, "staging", true},
		{true, "PROD", true},
		{true, "dev", false},
		{true, "test", false},
		{true, "", false},
		{false, "prod", false},
		{false, "dev", false},
	} {
		reason := debugBootRefusalReason(&config.Config{Debug: tc.debug, Env: tc.env})
		if tc.want {
			require.NotEmpty(t, reason, "debug=%v env=%q", tc.debug, tc.env)
		} else {
			require.Empty(t, reason, "debug=%v env=%q", tc.debug, tc.env)
		}
		t.Logf("cfg.Debug=%v cfg.Env=%q -> reason=%q", tc.debug, tc.env, reason)
	}
	require.Empty(t, debugBootRefusalReason(nil))
}

// TestDebugBootGateRefusesBeforeServiceStart — AC9. With an injected fatal
// recorder, a prod+DEBUG cfg produces exactly one FATAL with a non-empty
// reason and RunWithDeps returns before any downstream stage runs.
func TestDebugBootGateRefusesBeforeServiceStart(t *testing.T) {
	debugSetGate(t, false) // restored at cleanup even though RunWithDeps latches cfg.Debug=true
	debugObserver(t)
	type fatalCall struct {
		msg    string
		reason string
	}
	var calls []fatalCall
	prev := debugBootFatal
	debugBootFatal = func(msg string, fields ...zap.Field) {
		call := fatalCall{msg: msg}
		for _, field := range fields {
			if field.Key == "reason" {
				call.reason = field.String
			}
		}
		calls = append(calls, call)
	}
	t.Cleanup(func() { debugBootFatal = prev })

	cfg := &config.Config{Env: "prod", Debug: true}
	done := make(chan struct{})
	go func() {
		RunWithDeps(context.Background(), cfg, Deps{})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunWithDeps did not return after the boot gate refused")
	}

	require.Len(t, calls, 1)
	require.Contains(t, calls[0].msg, "refusing production boot with DEBUG=1")
	require.NotEmpty(t, calls[0].reason)
	t.Logf("boot gate FATAL: msg=%q reason=%q", calls[0].msg, calls[0].reason)
}

// TestJoinTicketDenialEnvelopeUnchanged — AC11. The refusal still carries
// Core's byte-identical UNAUTHENTICATED envelope with no new field.
func TestJoinTicketDenialEnvelopeUnchanged(t *testing.T) {
	logs := debugObserver(t)
	debugSetGate(t, true)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestOther), joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unauthenticated, st.Code())
	require.Equal(t, "invalid or expired token", st.Message())
	require.Equal(t, status.Code(grpcAuthDenied), st.Code())
	require.Equal(t, status.Convert(grpcAuthDenied).Message(), st.Message())
	t.Logf("DEBUG records emitted (envelope still byte-identical): %d", len(logs.All()))
}

// TestJoinTicketTenantDenialLogsRedactedWarn — AC25. Exactly one WARN at
// the tenant branch with only the four allowed fields, request_id present.
func TestJoinTicketTenantDenialLogsRedactedWarn(t *testing.T) {
	debugSetGate(t, false)
	logs := debugObserver(t)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	ctx := debugIncomingCtx(raw, "", "req-409-warn")
	resp, err := joinTicketCall(t, srv, ctx, joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	require.Equal(t, 1, debugCountAt(logs, zap.WarnLevel, "tenant denial"))
	f := debugFindEntry(t, logs, zap.WarnLevel, "tenant denial").ContextMap()
	require.Len(t, f, 4)
	require.Equal(t, debugBranchTenantAbsent, f["outcome"])
	require.Equal(t, "req-409-warn", f["request_id"])
	require.Equal(t, false, f["tenant_metadata_present"])
	require.Equal(t, false, f["tenant_match"])
	for _, forbidden := range []string{"cause", "grpc_code", "fingerprint", "claims", "sub", "tenant"} {
		require.NotContains(t, f, forbidden)
	}
	t.Logf("WARN_CONTRACT_OK outcome=%v request_id=%v booleans=%v/%v",
		f["outcome"], f["request_id"], f["tenant_metadata_present"], f["tenant_match"])
}

// TestJoinTicketTenantDenialWarnHasNoSecrets — AC26. Adversarial bearer,
// claim map, signing secret and participant id sentinels all reach the
// handler; none appears in the captured WARN.
func TestJoinTicketTenantDenialWarnHasNoSecrets(t *testing.T) {
	debugSetGate(t, false)
	logs := debugObserver(t)
	const participantSentinel = "participant-id-sentinel-409"
	const claimSentinel = "claim-value-sentinel-409"
	const secretSentinel = "jwt-secret-sentinel-409"
	t.Setenv(joinTicketSecretEnv, secretSentinel)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	claims := debugTestClaims(participantSentinel, joinTicketTestTenant, []string{"c.consumer"})
	claims["note"] = claimSentinel
	raw := debugCraftJWT(t, claims, authTestCoreSecret)
	sig := strings.Split(raw, ".")[2]

	ctx := debugIncomingCtx(raw, joinTicketTestOther, "req-409-redact")
	resp, err := joinTicketCall(t, srv, ctx, joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	require.Equal(t, 1, debugCountAt(logs, zap.WarnLevel, "tenant denial"))
	warn := debugRenderLogs(logs.FilterLevelExact(zap.WarnLevel))
	for _, sentinel := range []string{raw, sig, participantSentinel, claimSentinel, secretSentinel, "Bearer "} {
		require.NotContains(t, warn, sentinel, "WARN leaked %q", sentinel)
	}
	t.Log("WARN_REDACTION_OK adversarial bearer/claims/secret/participant sentinels absent from WARN")
}

// TestJoinTicketTenantDenialWarnInProductionMode — AC27. Production
// discriminator on: the WARN is still emitted, while DEBUG=1 production
// remains FATAL at boot.
func TestJoinTicketTenantDenialWarnInProductionMode(t *testing.T) {
	debugSetGate(t, false)
	logs := debugObserver(t)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	ctx := joinTicketTestCtx(raw, joinTicketTestOther)
	resp, err := joinTicketCall(t, srv, ctx, joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	require.Equal(t, 1, debugCountAt(logs, zap.WarnLevel, "tenant denial"))
	f := debugFindEntry(t, logs, zap.WarnLevel, "tenant denial").ContextMap()
	require.Equal(t, debugBranchTenantMismatch, f["outcome"])
	require.NotEmpty(t, debugBootRefusalReason(&config.Config{Env: "prod", Debug: true}))
	require.Empty(t, debugBootRefusalReason(&config.Config{Env: "prod", Debug: false}))
	t.Log("WARN_PROD_OK WARN emitted in production mode; DEBUG=1 prod still FATAL")
}

// TestDebugLogsRawDecodedClaims — AC28. The DEBUG record carries the
// decoded claim map verbatim under the structured `claims` field.
func TestDebugLogsRawDecodedClaims(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	const subSentinel = "claim-sub-sentinel-409"
	const tenantSentinel = "claim-tenant-sentinel-409"
	claims := debugTestClaims(subSentinel, tenantSentinel, []string{"c.consumer"})
	exp := claims["exp"].(int64)
	raw := debugCraftJWT(t, claims, authTestCoreSecret)

	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, ""), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	f := debugFindEntry(t, logs, zap.DebugLevel, "tenant refusal").ContextMap()
	decoded, ok := f["claims"].(map[string]interface{})
	require.True(t, ok, "claims must be a structured map field, got %T", f["claims"])
	require.Equal(t, subSentinel, decoded["sub"])
	require.Equal(t, tenantSentinel, decoded["tenant"])
	require.EqualValues(t, exp, decoded["exp"])
	roles, ok := decoded["roles"].([]interface{})
	require.True(t, ok)
	require.Equal(t, "c.consumer", roles[0])
	t.Logf("decoded claims field: sub=%v roles=%v tenant=%v exp=%v",
		decoded["sub"], decoded["roles"], decoded["tenant"], decoded["exp"])
}

// TestDebugNeverLogsTokenOrSignature — AC29. The same DEBUG-enabled
// branch never emits the bearer string, serialized JWT, signature segment,
// header values or secret material.
func TestDebugNeverLogsTokenOrSignature(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)
	const secretSentinel = "never-log-this-secret-409"
	t.Setenv(joinTicketSecretEnv, secretSentinel)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	raw := debugCraftJWT(t, debugTestClaims(joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"}), "wrong-secret-409")
	parts := strings.Split(raw, ".")
	require.Len(t, parts, 3)

	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestTenant), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
	require.Equal(t, 1, debugCountAt(logs, zap.DebugLevel, "token denied"))

	out := debugRenderLogs(logs)
	for _, forbidden := range []string{raw, parts[2], "Bearer " + raw, secretSentinel, "Authorization", "Cookie", "Origin"} {
		require.NotContains(t, out, forbidden, "DEBUG output leaked %q", forbidden)
	}
	t.Log("DEBUG never logged bearer, serialized JWT, signature, headers or secret")
}

// TestWarnStillRedactedWithClaimsAvailable — AC30. With the decoded claim
// map computed and available (DEBUG on), and again with prod discriminator
// on (DEBUG off), the WARN stays limited to outcome/request_id/booleans.
func TestWarnStillRedactedWithClaimsAvailable(t *testing.T) {
	const claimSub = "warn-claim-sub-sentinel-409"
	const claimTenant = "warn-claim-tenant-sentinel-409"

	for _, tc := range []struct {
		name  string
		debug bool
		env   string
	}{
		{"claims available in dev", true, "dev"},
		{"claims available in prod posture", false, "prod"},
	} {
		debugSetGate(t, tc.debug)
		logs := debugObserver(t)
		t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		raw := debugCraftJWT(t, debugTestClaims(claimSub, claimTenant, []string{"c.consumer"}), authTestCoreSecret)

		resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, joinTicketTestOther), joinTicketTestOther, joinTicketTestRoom, joinTicketTestPeer)
		joinTicketRequireDenied(t, resp, err)

		require.Equal(t, 1, debugCountAt(logs, zap.WarnLevel, "tenant denial"))
		warn := debugRenderLogs(logs.FilterLevelExact(zap.WarnLevel))
		for _, forbidden := range []string{claimSub, claimTenant, "c.consumer", "cause", "claims", "fingerprint"} {
			require.NotContains(t, warn, forbidden, "%s: WARN leaked %q", tc.name, forbidden)
		}
		if tc.debug {
			out := debugRenderLogs(logs.FilterLevelExact(zap.DebugLevel))
			require.Contains(t, out, claimSub, "DEBUG must carry the decoded claim map")
		}
		t.Logf("%s: WARN redacted, DEBUG claims=%v", tc.name, tc.debug)
	}
}

// TestDebugIncludesStackAtRefusalSite — AC31. The tenant-refusal DEBUG
// record carries exactly one structured `stack` field whose top frame is
// the refusal site (IssueSessionTicket), not the authLogDebug helper.
func TestDebugIncludesStackAtRefusalSite(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, ""), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	e := debugFindEntry(t, logs, zap.DebugLevel, "tenant refusal")
	stack, ok := e.ContextMap()["stack"].(string)
	require.True(t, ok, "stack must be a structured string field, got %T", e.ContextMap()["stack"])
	require.NotEmpty(t, stack)
	top := strings.TrimSpace(strings.SplitN(stack, "\n", 2)[0])
	require.Contains(t, top, "IssueSessionTicket", "top frame must be the refusal site: %s", top)
	require.NotContains(t, top, "authLogDebug", "top frame must not be the helper: %s", top)
	require.Contains(t, stack, "auth_grpc_join_ticket.go", "refusal site file must appear on the stack")
	n := 0
	for _, field := range e.Context {
		if field.Key == "stack" {
			n++
		}
	}
	require.Equal(t, 1, n, "exactly one stack field per DEBUG record")
	t.Logf("STACK_TOP_FRAME_OK %s", top)
}

// TestWarnNeverIncludesStack — AC32. With DEBUG=1 enabled in dev, the
// always-on tenant-denial WARN still carries no `stack` field, while the
// DEBUG record at the same branch does.
func TestWarnNeverIncludesStack(t *testing.T) {
	debugSetGate(t, true)
	logs := debugObserver(t)
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})

	resp, err := joinTicketCall(t, srv, joinTicketTestCtx(raw, ""), joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)

	warns := logs.FilterLevelExact(zap.WarnLevel).All()
	require.NotEmpty(t, warns, "the tenant denial must emit a WARN")
	for _, warn := range warns {
		require.NotContains(t, warn.ContextMap(), "stack")
		for _, field := range warn.Context {
			require.NotEqual(t, "stack", field.Key)
		}
	}
	// Non-vacuous negative: the DEBUG record from the same refusal does
	// carry the field while the gate is on.
	require.Contains(t, debugFindEntry(t, logs, zap.DebugLevel, "tenant refusal").ContextMap(), "stack")
	t.Log("WARN_NO_STACK_OK tenant-denial WARN has no stack field with DEBUG=1")
}
