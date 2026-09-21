package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/uptrace/bun/driver/pgdriver"
)

func TestAuditRecordCanonicalForm(t *testing.T) {
	actorID := "u_9f3k"

	rec := AuditRecord{
		Version:      "1",
		Action:       "booking_created",
		ActorType:    "user",
		ActorID:      &actorID,
		ResourceType: "booking",
		ResourceID:   "b_xyz789",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"provider_id":"p_9f3k"}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	var m map[string]interface{}
	if err := json.Unmarshal(canon, &m); err != nil {
		t.Fatalf("canonicalForm produced invalid JSON: %v", err)
	}

	for _, want := range []string{"version", "action", "actor_type", "actor_id", "resource_type", "resource_id", "outcome", "metadata"} {
		if _, ok := m[want]; !ok {
			t.Errorf("canonicalForm missing field %q", want)
		}
	}

	for _, forbidden := range []string{"id", "signature", "signer_kid", "occurred_at"} {
		if _, ok := m[forbidden]; ok {
			t.Errorf("canonicalForm must NOT contain %q", forbidden)
		}
	}

	if got := m["metadata"].(map[string]interface{})["provider_id"]; got != "p_9f3k" {
		t.Errorf("canonicalForm metadata = %v, want provider_id=p_9f3k", m["metadata"])
	}

	canon2, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm (2nd call): %v", err)
	}
	if string(canon) != string(canon2) {
		t.Error("canonicalForm is not deterministic")
	}
}

func TestAuditRecordCanonicalFormWithNullables(t *testing.T) {
	rec := AuditRecord{
		Version:      "1",
		Action:       "login",
		ActorType:    "user",
		ResourceType: "session",
		ResourceID:   "s_abc",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	var m map[string]interface{}
	if err := json.Unmarshal(canon, &m); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	for _, nullable := range []string{"actor_id", "actor_ip_hash", "session_id", "failure_reason", "envelope_hash", "rubric_version", "stage"} {
		if v, ok := m[nullable]; !ok || v != nil {
			t.Errorf("canonicalForm[%q] = %v, want null present", nullable, v)
		}
	}
}

func TestCanonicalFormDeterminismAcrossKeys(t *testing.T) {
	rec1 := AuditRecord{
		Version:      "1",
		Action:       "action1",
		ActorType:    "user",
		ResourceType: "resource",
		ResourceID:   "r1",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"a":1}`),
	}
	rec2 := AuditRecord{
		Version:      "1",
		Action:       "action1",
		ActorType:    "user",
		ResourceType: "resource",
		ResourceID:   "r1",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"a":2}`),
	}

	c1, _ := rec1.canonicalForm()
	c2, _ := rec2.canonicalForm()
	if string(c1) == string(c2) {
		t.Error("Different metadata should produce different canonical forms")
	}
}

func TestCanonicalFormOmitsNonDeterministicFields(t *testing.T) {
	id := uuid.New()
	actorID := "u_test"
	now := time.Now()

	rec := AuditRecord{
		ID:            id,
		OccurredAt:    now,
		Signature:     "vault:ed25519:abc123",
		SignerKID:     "acme/audit-signing/v1",
		Version:       "1",
		Action:        "test_action",
		ActorType:     "system",
		ActorID:       &actorID,
		ResourceType:  "test",
		ResourceID:    "t_1",
		Outcome:       "success",
		Metadata:      json.RawMessage(`{}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	canonStr := string(canon)

	if contains(canonStr, id.String()) {
		t.Error("canonicalForm must not contain id")
	}
	if contains(canonStr, "vault:ed25519:abc123") {
		t.Error("canonicalForm must not contain signature")
	}
	if contains(canonStr, "acme/audit-signing/v1") {
		t.Error("canonicalForm must not contain signer_kid")
	}
	if contains(canonStr, now.Format(time.RFC3339Nano)) {
		t.Error("canonicalForm must not contain occurred_at")
	}
}

func TestSQLAuditLoggerLogValidation(t *testing.T) {
	// Use "pg" driver with unreachable DSN — tests exercise validation
	// paths that fire before any DB or Transit I/O.
	db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	svc := &SQLAuditLogger{db: db, slug: "acme"}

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

func TestSQLAuditLoggerVerifyNilID(t *testing.T) {
	db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	svc := &SQLAuditLogger{db: db, slug: "acme"}
	_, err = svc.Verify(context.Background(), uuid.Nil)
	if err == nil {
		t.Error("Verify with nil ID should error")
	}
}

func TestNewSQLAuditLoggerValidation(t *testing.T) {
	if _, err := NewSQLAuditLogger(nil, nil, "acme"); err == nil {
		t.Error("NewSQLAuditLogger should reject nil DB")
	}

	db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	if _, err := NewSQLAuditLogger(db, nil, "acme"); err == nil {
		t.Error("NewSQLAuditLogger should reject nil transit")
	}
}

func TestActorTypeValues(t *testing.T) {
	tests := []struct {
		name string
		at   ActorType
		want string
	}{
		{"user", ActorTypeUser, "user"},
		{"system", ActorTypeSystem, "system"},
		{"service", ActorTypeService, "service"},
	}
	for _, tt := range tests {
		if string(tt.at) != tt.want {
			t.Errorf("ActorType %s = %q, want %q", tt.name, tt.at, tt.want)
		}
	}
}

func TestOptionTypes(t *testing.T) {
	var o logOptions

	WithFailureReason("denied")(&o)
	if o.failureReason == nil || *o.failureReason != "denied" {
		t.Error("WithFailureReason failed")
	}

	WithEnvelopeHash("sha256:abc")(&o)
	if o.envelopeHash == nil || *o.envelopeHash != "sha256:abc" {
		t.Error("WithEnvelopeHash failed")
	}

	WithRubricVersion("v3.2")(&o)
	if o.rubricVersion == nil || *o.rubricVersion != "v3.2" {
		t.Error("WithRubricVersion failed")
	}

	WithStage("graph")(&o)
	if o.stage == nil || *o.stage != "graph" {
		t.Error("WithStage failed")
	}

	WithMetadata(map[string]any{"key": "value"})(&o)
	if o.metadata["key"] != "value" {
		t.Error("WithMetadata failed")
	}

	WithActorIPHash("iphash123")(&o)
	if o.actorIPHash == nil || *o.actorIPHash != "iphash123" {
		t.Error("WithActorIPHash failed")
	}

	sid := uuid.New()
	WithSessionID(sid)(&o)
	if o.sessionID == nil || *o.sessionID != sid {
		t.Error("WithSessionID failed")
	}

	WithOutcome("failure")(&o)
	if o.outcome == nil || *o.outcome != "failure" {
		t.Error("WithOutcome failed")
	}
}

func TestMetadataDefaultEmptyJSON(t *testing.T) {
	rec := AuditRecord{
		Version:      "1",
		Action:       "test",
		ActorType:    "system",
		ResourceType: "test",
		ResourceID:   "r1",
		Outcome:      "success",
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	var m map[string]interface{}
	json.Unmarshal(canon, &m)

	if md, ok := m["metadata"].(map[string]interface{}); !ok || len(md) != 0 {
		t.Errorf("default metadata = %v, want empty map", m["metadata"])
	}
}

func TestSQLAuditLoggerImplementsInterface(t *testing.T) {
	var _ AuditLogger = (*SQLAuditLogger)(nil)
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 || hasIndex(s, substr))
}

func hasIndex(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
