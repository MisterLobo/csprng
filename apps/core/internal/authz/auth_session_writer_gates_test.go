package authz

// TKT-416e: additional hermetic negatives for the two running modes. They
// keep the fake fail-closed against production and prove every failure of
// the production handles denies without a venue, DSN or service.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

const authSessionUnreachableDSN = "postgres://u:p@127.0.0.1:1/db?connect_timeout=1&sslmode=disable"

func TestMemoryAuthSessionWriterRefusesProduction(t *testing.T) {
	for _, env := range []string{"prod", "production", "staging", " PROD "} {
		w, err := NewMemoryAuthSessionWriter(env)
		if err == nil || w != nil {
			t.Errorf("NewMemoryAuthSessionWriter(%q) = (%v, %v), want refusal", env, w, err)
		}
	}
	w, err := NewMemoryAuthSessionWriter("test")
	if err != nil || w == nil {
		t.Fatalf("NewMemoryAuthSessionWriter(test) = (%v, %v), want fake", w, err)
	}
	if err := w.Upsert(context.Background(), AuthSessionScope{}, AuthSessionRow{}); err == nil {
		t.Fatal("invalid row was written by the fake")
	}
}

func TestAuthSessionTenantTxFailClosedWithoutHandle(t *testing.T) {
	ctx := context.Background()
	var zero *pgAuthSessionTenantTx
	if zero.hasTx() {
		t.Fatal("zero transaction claims an open handle")
	}
	if err := zero.SetSearchPath(ctx, "tenant_acme"); err == nil {
		t.Error("SetSearchPath without a handle must deny")
	}
	if _, err := zero.CurrentSchema(ctx); err == nil {
		t.Error("CurrentSchema without a handle must deny")
	}
	if err := zero.Upsert(ctx, authSessionTestRow("sess-a", "family-a", time.Now().Add(time.Hour).Unix())); err == nil {
		t.Error("Upsert without a handle must deny")
	}
	if err := zero.Commit(); err == nil {
		t.Error("Commit without a handle must deny")
	}
	if err := zero.Close(); err != nil {
		t.Errorf("Close on zero transaction = %v, want nil", err)
	}
	if _, err := newPgAuthSessionTenantTx(ctx, authSessionUnreachableDSN, "bad.schema", nil); err == nil {
		t.Error("invalid resolved schema must deny before opening a handle")
	}
	if _, err := newPgAuthSessionTenantTx(ctx, authSessionUnreachableDSN, "tenant_acme", nil); err == nil {
		t.Error("unreachable tenant handle must deny before any write")
	}
}

func TestDurableRefreshFamilyBackendFailClosedWithoutVenue(t *testing.T) {
	ctx := context.Background()
	backend := NewPgRefreshFamilyBackend(authSessionUnreachableDSN)
	binding := RefreshBinding{
		JTI:       "jti-no-venue",
		FamilyID:  "family-no-venue",
		SessionID: "sess-no-venue",
		ExpiresAt: time.Now().Add(time.Hour).UTC(),
	}
	if err := backend.Put(ctx, "tenant_acme", binding); err == nil {
		t.Error("Put without a venue must deny")
	}
	if _, err := backend.ByFamily(ctx, "tenant_acme", "family-no-venue"); err == nil {
		t.Error("ByFamily without a venue must deny")
	}
	if _, err := backend.ByJTI(ctx, "tenant_acme", "jti-no-venue"); err == nil {
		t.Error("ByJTI without a venue must deny")
	}
	if _, err := backend.LiveSIDs(ctx, "tenant_acme", "family-no-venue"); err == nil {
		t.Error("LiveSIDs without a venue must deny")
	}
	if err := backend.Put(ctx, "bad.schema", binding); err == nil {
		t.Error("Put with an invalid resolved scope must deny before a dial")
	}

	adapter := NewDurableRefreshFamily("tenant_acme", backend)
	adapter.Record("jti-no-venue", "family-no-venue", "sess-no-venue", binding.ExpiresAt.Unix())
	if adapter.LastError() == nil {
		t.Error("failed binding commit must be recorded")
	}
	if got := adapter.Members("family-no-venue"); len(got) != 0 {
		t.Errorf("Members after failed commit = %v, want no partial family", got)
	}
	if got := adapter.FamilyOf("jti-no-venue"); got != "" {
		t.Errorf("FamilyOf after failed commit = %q, want empty", got)
	}
}

func TestDurableRefreshFamilyRejectsInvalidInputs(t *testing.T) {
	backend := newMemoryRefreshFamilyBackend()
	adapter := NewDurableRefreshFamily("tenant_acme", backend)
	future := time.Now().Add(time.Hour).Unix()
	adapter.Record("", "family-invalid", "sess-invalid", future)
	adapter.Record("jti-invalid", "", "sess-invalid", future)
	adapter.Record("jti-invalid", "family-invalid", "bad sid", future)
	if len(backend.bindings) != 0 {
		t.Fatalf("invalid bindings were committed: %v", backend.bindings)
	}
	if got := adapter.Members(""); len(got) != 0 {
		t.Errorf("Members with empty family = %v, want none", got)
	}
	if got := adapter.FamilyOf(""); got != "" {
		t.Errorf("FamilyOf with empty jti = %q, want empty", got)
	}
	backend.setFail(context.Canceled)
	if got := adapter.Members("family-invalid"); len(got) != 0 {
		t.Errorf("Members after backend error = %v, want none", got)
	}
	if got := adapter.FamilyOf("jti-invalid"); got != "" {
		t.Errorf("FamilyOf after backend error = %q, want empty", got)
	}
}

func TestAuthSessionWriterBoundariesHold(t *testing.T) {
	var nilWriter *pgAuthSessionWriter
	if err := nilWriter.Upsert(context.Background(), AuthSessionScope{TenantID: uuid.NewString()}, authSessionTestRow("sess-nil", "family-nil", time.Now().Add(time.Hour).Unix())); err == nil {
		t.Fatal("typed-nil production writer must deny")
	}
	if !validAuthSessionSchema("tenant_acme") || validAuthSessionSchema("tenant_acme;DROP") {
		t.Fatal("schema guard must accept resolved names and reject DDL injection shapes")
	}
	if got := quoteAuthSessionIdent(`tenant_a"b`); got != `"tenant_a""b"` {
		t.Fatalf("identifier quoting = %q, want doubled embedded quotes", got)
	}
	if validAuthSessionRow(authSessionTestRow("bad sid", "family-bad", time.Now().Add(time.Hour).Unix())) {
		t.Fatal("malformed sid must not pass the row guard")
	}
}
