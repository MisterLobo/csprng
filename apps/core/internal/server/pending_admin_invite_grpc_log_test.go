package server

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// TKT-316o — the CORE half of the accept path logs where the rejection
// actually happens. These pins prove the gRPC events are core.accept.* and
// carry no token, email or record bytes, and that the exact error class is
// recovered via errors.Is.

const (
	logTestToken = "raw-super-secret-bearer-token"
	logTestEmail = "secret-admin@example.com"
)

func assertNoPIIInAcceptLogs(t *testing.T, logs *observer.ObservedLogs, secretRecord []byte) {
	t.Helper()
	entries := logs.All()
	require.NotEmpty(t, entries)
	for _, e := range entries {
		require.True(t, strings.HasPrefix(e.Message, "core.accept."), "event %q is not core.accept.*", e.Message)
		var b strings.Builder
		b.WriteString(e.Message)
		for k, v := range e.ContextMap() {
			b.WriteString(" ")
			b.WriteString(k)
			b.WriteString("=")
			b.WriteString(fmt.Sprint(v))
		}
		text := b.String()
		secrets := []string{logTestToken, logTestEmail, "@example.com"}
		if len(secretRecord) > 0 {
			secrets = append(secrets, string(secretRecord))
		}
		for _, secret := range secrets {
			require.NotContains(t, text, secret, "log event %q leaked a secret", e.Message)
		}
	}
}

func TestAcceptInvitationLogsDenialClassWithoutPII(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	prev := log
	log = zap.New(core)
	defer func() { log = prev }()

	secretRecord := []byte("secret-opaque-record-bytes")
	srv := &JourneyGRPCServer{
		Svc: &journey.Service{Tenants: journey.NewMemTenantStore()},
		AcceptInviteFn: func(context.Context, string, string, []byte) (*authz.InviteAcceptResult, error) {
			return nil, authz.ErrEnrollmentDenied
		},
	}
	_, err := srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: logTestToken, Email: logTestEmail, Record: secretRecord,
	})
	require.Error(t, err)
	assertNoPIIInAcceptLogs(t, logs, secretRecord)

	var sawResult bool
	for _, e := range logs.All() {
		if e.Message != "core.accept.rpc.result" {
			continue
		}
		sawResult = true
		fields := e.ContextMap()
		require.Equal(t, false, fields["ok"])
		require.Equal(t, "denied", fields["error_class"])
	}
	require.True(t, sawResult, "missing core.accept.rpc.result with the exact error class")
}

func TestAcceptInvitationLogsShapeDenialWithoutPII(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	prev := log
	log = zap.New(core)
	defer func() { log = prev }()

	srv := &JourneyGRPCServer{
		Svc: &journey.Service{Tenants: journey.NewMemTenantStore()},
		AcceptInviteFn: func(context.Context, string, string, []byte) (*authz.InviteAcceptResult, error) {
			t.Fatal("shape violation must deny before the accept seam is called")
			return nil, nil
		},
	}
	_, err := srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: logTestToken, Email: logTestEmail, Record: nil,
	})
	require.Error(t, err)
	assertNoPIIInAcceptLogs(t, logs, nil)
}
