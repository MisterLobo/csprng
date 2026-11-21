package authz

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// TKT-316o — the core.accept.* events emitted on the invite-accept decision
// path must carry NO bearer material: no raw token, no email/sub, no OPAQUE
// record bytes. The only token identifier is the SHA-256 fingerprint.

// loggingStatusDirectory is the TenantDirectory used by the log fixture: it
// admits one explicit status and reports that status on the resolved row so
// core.accept.resolve_row carries the row's actual status.
type loggingStatusDirectory struct {
	slug   string
	id     uuid.UUID
	status string
}

func (d loggingStatusDirectory) ResolveTenant(_ context.Context, slug string, statuses ...string) (TenantResolution, error) {
	if slug != d.slug {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	for _, s := range resolveTenantStatuses(statuses) {
		if s == d.status {
			return TenantResolution{ID: d.id, SchemaName: ChannelSchemaName(slug), Slug: slug, Status: d.status}, nil
		}
	}
	return TenantResolution{}, ErrEnrollmentDenied
}

func TestAcceptInviteLogsNoPII(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	prev := acceptLog
	acceptLog = zap.New(core)
	defer func() { acceptLog = prev }()

	const (
		secretToken = "pending-this-is-a-secret-bearer-capability"
		secretEmail = "secret-founder@example.com"
	)
	secretRecord := []byte("OPAQUE-record-secret-bytes-do-not-log")

	ctx := context.Background()
	h := newEnrollHarness()
	h.deps.Tenants = loggingStatusDirectory{slug: "wait-co", id: uuid.New(), status: "waiting_for_payment"}
	if _, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "wait-co", Email: secretEmail, Role: RoleOrgAdmin,
		Token: secretToken, ExpiresAt: h.now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("CreatePendingAdminInvite: %v", err)
	}

	if _, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token: secretToken, Email: secretEmail, Record: secretRecord,
	}); err != nil {
		t.Fatalf("AcceptInvite: %v", err)
	}

	entries := logs.All()
	if len(entries) == 0 {
		t.Fatal("no core.accept.* log events emitted")
	}
	var sawResolveRow, sawComplete bool
	for _, e := range entries {
		if !strings.HasPrefix(e.Message, "core.accept.") {
			t.Fatalf("log event %q is not in the core.accept.* family", e.Message)
		}
		var blob strings.Builder
		blob.WriteString(e.Message)
		for k, v := range e.ContextMap() {
			blob.WriteString(" ")
			blob.WriteString(k)
			blob.WriteString("=")
			blob.WriteString(fmt.Sprint(v))
		}
		text := blob.String()
		for _, secret := range []string{secretToken, secretEmail, string(secretRecord), "founder@example.com", "@example.com"} {
			if strings.Contains(text, secret) {
				t.Errorf("log event %q leaked %q: %s", e.Message, secret, text)
			}
		}
		if e.Message == "core.accept.resolve_row" {
			sawResolveRow = true
			status, _ := e.ContextMap()["row_status"].(string)
			if status != "waiting_for_payment" {
				t.Errorf("core.accept.resolve_row row_status=%q, want waiting_for_payment", status)
			}
		}
		if e.Message == "core.accept.complete" {
			sawComplete = true
		}
	}
	if !sawResolveRow {
		t.Error("missing core.accept.resolve_row event with the row's actual status")
	}
	if !sawComplete {
		t.Error("missing core.accept.complete event")
	}
}
