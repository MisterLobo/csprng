package models

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	_ "github.com/uptrace/bun/driver/pgdriver"
)

// TestAuditBunColumns verifies that the Bun models render the expected
// columns. We use the unreachable-DSN pattern (no I/O): Bun only renders
// SQL from the dialect without a live database.
func TestAuditBunColumns(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	// AuditLog columns
	auditLogSQL, err := db.NewCreateTable().Model((*AuditLog)(nil)).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("CreateTable AuditLog: %v", err)
	}
	wantAuditLogCols := []string{
		"id", "occurred_at", "version", "action", "actor_type", "actor_id",
		"actor_ip_hash", "session_id", "resource_type", "resource_id",
		"outcome", "failure_reason", "envelope_hash", "rubric_version", "stage",
		"metadata", "signature", "signer_kid",
	}
	for _, col := range wantAuditLogCols {
		if !strings.Contains(string(auditLogSQL), `"`+col+`"`) {
			t.Errorf("AuditLog missing column %q — got:\n%s", col, auditLogSQL)
		}
	}

	// AuditLogOutbox columns
	outboxSQL, err := db.NewCreateTable().Model((*AuditLogOutbox)(nil)).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("CreateTable AuditLogOutbox: %v", err)
	}
	wantOutboxCols := []string{
		"id", "audit_log_id", "tenant_id", "event_type", "payload",
		"created_at", "processed", "processed_at", "attempts", "last_error",
	}
	for _, col := range wantOutboxCols {
		if !strings.Contains(string(outboxSQL), `"`+col+`"`) {
			t.Errorf("AuditLogOutbox missing column %q — got:\n%s", col, outboxSQL)
		}
	}
}

// TestAuditBunInTenantModels verifies that both audit models are included
// in TenantModels() so they are auto-created in every tenant schema by
// EnsureTenantSchema.
func TestAuditBunInTenantModels(t *testing.T) {
	models := TenantModels()
	foundLog := false
	foundOutbox := false
	for _, m := range models {
		switch m.(type) {
		case *AuditLog:
			foundLog = true
		case *AuditLogOutbox:
			foundOutbox = true
		}
	}
	if !foundLog {
		t.Error("TenantModels() must include (*AuditLog)(nil)")
	}
	if !foundOutbox {
		t.Error("TenantModels() must include (*AuditLogOutbox)(nil)")
	}
}

// TestAuditLogNoTenantIDColumn enforces the design constraint from
// rbac-rls.md §3.3: tenant-scoped tables MUST NOT carry a tenant_id
// column. The outbox table DOES carry a tenant_id column (it is the
// tenant identifier used for routing to NATS subjects), so we only
// assert this for AuditLog.
func TestAuditLogNoTenantIDColumn(t *testing.T) {
	if hasFieldNamed((*AuditLog)(nil), "TenantID") {
		t.Error("AuditLog must not declare a TenantID field per rbac-rls.md §3.3")
	}
	if hasFieldNamed((*AuditLog)(nil), "TenantId") {
		t.Error("AuditLog must not declare a TenantId field per rbac-rls.md §3.3")
	}
}
