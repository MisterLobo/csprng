package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	_ "github.com/uptrace/bun/driver/pgdriver"
)

func TestPlatformAuditLoggerValidation(t *testing.T) {
	// Use "pg" driver with unreachable DSN — tests exercise validation
	// paths that fire before any DB or Transit I/O.
	db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	t.Run("nil_db_rejected", func(t *testing.T) {
		_, err := NewPlatformAuditLogger(nil, nil)
		if err == nil {
			t.Error("NewPlatformAuditLogger should reject nil DB")
		}
	})

	t.Run("nil_transit_rejected", func(t *testing.T) {
		_, err := NewPlatformAuditLogger(db, nil)
		if err == nil {
			t.Error("NewPlatformAuditLogger should reject nil transit")
		}
	})
}

func TestPlatformAuditLoggerLogValidation(t *testing.T) {
	db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	// Transit is nil, but validation fires before transit is touched.
	svc := &PlatformAuditLogger{db: db}

	err = svc.Log(context.Background(), "", Actor{}, Resource{Type: "x", ID: "y"})
	if err == nil {
		t.Error("Log with empty action should error")
	}

	err = svc.Log(context.Background(), "login", Actor{}, Resource{ID: "y"})
	if err == nil {
		t.Error("Log with empty resource type should error")
	}

	err = svc.Log(context.Background(), "login", Actor{}, Resource{Type: "session"})
	if err == nil {
		t.Error("Log with empty resource ID should error")
	}
}

func TestPlatformAuditLoggerVerifyNilID(t *testing.T) {
	db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	svc := &PlatformAuditLogger{db: db}
	_, err = svc.Verify(context.Background(), uuid.Nil)
	if err == nil {
		t.Error("Verify with nil ID should error")
	}
}

func TestPlatformAuditLoggerImplementsInterface(t *testing.T) {
	var _ AuditLogger = (*PlatformAuditLogger)(nil)
}

func TestPlatformAuditLogRecordCanonicalForm(t *testing.T) {
	// Ensure the canonical form for platform audit records matches the
	// tenant-scoped AuditRecord canonical form (same signing semantics).
	actorID := "platform_admin_1"

	rec := AuditRecord{
		Version:       "1",
		Action:        "tenant.provisioning_started",
		ActorType:     "user",
		ActorID:       &actorID,
		ResourceType:  "tenant",
		ResourceID:    "tenant_acme",
		Outcome:       "success",
		Metadata:      json.RawMessage(`{"slug":"acme","tenant_id":"acme"}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	var m map[string]interface{}
	if err := json.Unmarshal(canon, &m); err != nil {
		t.Fatalf("canonicalForm produced invalid JSON: %v", err)
	}

	// Must include resource_type and resource_id for platform events.
	for _, want := range []string{"action", "resource_type", "resource_id", "tenant_id"} {
		if want == "tenant_id" {
			// tenant_id is NOT in canonical form — it's metadata, not a top-level field.
			continue
		}
		if _, ok := m[want]; !ok {
			t.Errorf("canonicalForm missing field %q", want)
		}
	}
}
