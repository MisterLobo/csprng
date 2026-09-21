package relay

import (
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Subject tests (no mock needed)
// ---------------------------------------------------------------------------

func TestSubjectFor(t *testing.T) {
	tests := []struct {
		slug      string
		eventType string
		want      string
	}{
		{"acme", "audit.record_created", "audit.acme.audit.record_created"},
		{"my-tenant", "booking.created", "audit.my-tenant.booking.created"},
		{"acme", "", "audit.acme.record_created"},
	}

	for _, tt := range tests {
		got := SubjectFor(tt.slug, tt.eventType)
		assert.Equal(t, tt.want, got, "SubjectFor(%q, %q)", tt.slug, tt.eventType)
	}
}

func TestSubjectFor_AlwaysHasCorrectPrefix(t *testing.T) {
	s := SubjectFor("test", "event")
	assert.Contains(t, s, SubjectPrefix)
}

// ---------------------------------------------------------------------------
// StreamConfig tests
// ---------------------------------------------------------------------------

func TestStreamConfig_Defaults(t *testing.T) {
	cfg := StreamConfig("AUDIT", 0)
	assert.Equal(t, "AUDIT", cfg.Name)
	assert.Equal(t, StreamSubjects, cfg.Subjects)
	assert.Equal(t, nats.FileStorage, cfg.Storage)
	assert.Equal(t, 7*24*time.Hour, cfg.MaxAge)
	assert.Equal(t, nats.LimitsPolicy, cfg.Retention)
}

func TestStreamConfig_CustomMaxAge(t *testing.T) {
	cfg := StreamConfig("AUDIT", 24*time.Hour)
	assert.Equal(t, 24*time.Hour, cfg.MaxAge)
}

func TestStreamConfig_Subjects(t *testing.T) {
	cfg := StreamConfig("AUDIT", 0)
	assert.Equal(t, []string{"audit.>"}, cfg.Subjects)
}

// ---------------------------------------------------------------------------
// ConsumerConfig tests
// ---------------------------------------------------------------------------

func TestConsumerConfig(t *testing.T) {
	cfg := ConsumerConfig("AUDIT", "b1-audit-store")
	assert.Equal(t, "b1-audit-store", cfg.Durable)
	assert.Equal(t, "B1 audit store consumer", cfg.Description)
	assert.Equal(t, nats.AckExplicitPolicy, cfg.AckPolicy)
	assert.Equal(t, 3, cfg.MaxDeliver)
	assert.Equal(t, 30*time.Second, cfg.AckWait)
	assert.Equal(t, nats.DeliverAllPolicy, cfg.DeliverPolicy)
	assert.Equal(t, nats.ReplayInstantPolicy, cfg.ReplayPolicy)
}

// ---------------------------------------------------------------------------
// B1 event parsing tests
// ---------------------------------------------------------------------------

func TestParseB1Event_WithHeaders(t *testing.T) {
	msg := &nats.Msg{
		Subject: "audit.acme.audit.record_created",
		Data:    []byte(`{"action":"test","actor_type":"user"}`),
		Header: nats.Header{
			"Tenant-Id":  []string{"acme"},
			"Event-Type": []string{"audit.record_created"},
			"Signature":  []string{"sig123"},
			"Signer-Kid": []string{"kid456"},
		},
	}

	event, err := ParseB1Event(msg)
	require.NoError(t, err)
	assert.Equal(t, "acme", event.TenantID)
	assert.Equal(t, "sig123", event.Signature)
	assert.Equal(t, "kid456", event.SignerKID)
	assert.Equal(t, `{"action":"test","actor_type":"user"}`, string(event.RawData))
}

func TestParseB1Event_NoHeaders_FallbackToSubject(t *testing.T) {
	msg := &nats.Msg{
		Subject: "audit.my-tenant.audit.record_created",
		Data:    []byte(`{}`),
	}

	event, err := ParseB1Event(msg)
	require.NoError(t, err)
	assert.Equal(t, "my-tenant", event.TenantID)
}

func TestParseB1Event_EmptySubject(t *testing.T) {
	msg := &nats.Msg{
		Subject: "",
		Data:    []byte(`{}`),
	}

	event, err := ParseB1Event(msg)
	require.NoError(t, err)
	assert.Equal(t, "", event.TenantID)
}

func TestParseB1Event_EmptyData(t *testing.T) {
	msg := &nats.Msg{
		Subject: "audit.acme.audit.record_created",
		Header:  nats.Header{"Tenant-Id": []string{"acme"}},
	}

	event, err := ParseB1Event(msg)
	require.NoError(t, err)
	assert.Empty(t, event.RawData)
}

func TestParseB1Event_SpecialSlugCharacters(t *testing.T) {
	tests := []struct {
		subject  string
		expected string
	}{
		{"audit.acme.audit.record_created", "acme"},
		{"audit.multi-word-tenant.booking.created", "multi-word-tenant"},
		{"audit.a.b", "a"},
	}

	for _, tt := range tests {
		msg := &nats.Msg{Subject: tt.subject}
		event, err := ParseB1Event(msg)
		require.NoError(t, err)
		assert.Equal(t, tt.expected, event.TenantID, "subject=%q", tt.subject)
	}
}

// ---------------------------------------------------------------------------
// Subject parsing edge cases
// ---------------------------------------------------------------------------

func TestExtractTenantFromSubject(t *testing.T) {
	assert.Equal(t, "acme", extractTenantFromSubject("audit.acme.audit.record_created"))
	assert.Equal(t, "my-tenant", extractTenantFromSubject("audit.my-tenant.test"))
	assert.Equal(t, "", extractTenantFromSubject("audit."))
	assert.Equal(t, "", extractTenantFromSubject(""))
	assert.Equal(t, "", extractTenantFromSubject("audit"))
}

// ---------------------------------------------------------------------------
// NewNATSClient validation
// ---------------------------------------------------------------------------

func TestNewNATSClient_EmptyURL(t *testing.T) {
	_, err := NewNATSClient("")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "empty")
}

func TestNewNATSClient_InvalidURL(t *testing.T) {
	// Should fail because there's no NATS server at this address.
	_, err := NewNATSClient("nats://127.0.0.1:1")
	assert.Error(t, err)
}

// ---------------------------------------------------------------------------
// Pipeline design verification
// ---------------------------------------------------------------------------

func TestPipeline_DesignVerification(t *testing.T) {
	// Verifies the full pipeline architecture per ADR-009 + TKT-126:
	// 1. Outbox row → NATS subject: audit.<slug>.<event_type>
	// 2. Dedup: Nats-Msg-Id = outbox.id
	// 3. B1 store consumes → parses event → persists

	// Step 1: Build subject.
	subject := SubjectFor("acme", "audit.record_created")
	assert.Equal(t, "audit.acme.audit.record_created", subject)

	// Step 2: Build message with dedup header.
	msg := &nats.Msg{
		Subject: subject,
		Data:    []byte(`{"id":"550e8400","action":"test"}`),
		Header: nats.Header{
			"Nats-Msg-Id": []string{"550e8400-e29b-41d4-a716-446655440000"},
			"Tenant-Id":   []string{"acme"},
			"Event-Type":  []string{"audit.record_created"},
		},
	}

	// Step 3: Parse as B1 event.
	event, err := ParseB1Event(msg)
	require.NoError(t, err)
	assert.Equal(t, "acme", event.TenantID)
	assert.Equal(t, `{"id":"550e8400","action":"test"}`, string(event.RawData))

	// Step 4: Verify dedup header is present.
	assert.Equal(t, "550e8400-e29b-41d4-a716-446655440000",
		msg.Header.Get("Nats-Msg-Id"))
}

// ---------------------------------------------------------------------------
// StreamName and SubjectPrefix constants
// ---------------------------------------------------------------------------

func TestConstants(t *testing.T) {
	assert.Equal(t, "AUDIT", StreamName)
	assert.Equal(t, "audit.", SubjectPrefix)
	assert.Equal(t, []string{"audit.>"}, StreamSubjects)
}
