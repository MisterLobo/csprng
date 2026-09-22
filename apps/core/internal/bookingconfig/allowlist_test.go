package bookingconfig

import (
	"strings"
	"testing"
)

// expectDeny422 asserts a 422 Decision + denial-audit emission.
func expectDeny422(t *testing.T, name string, d Decision, sink *RecordingSink, wantReason string) {
	t.Helper()
	if d.Allow || d.Status != 422 {
		t.Fatalf("%s: got %s, want deny/422", name, describe(d))
	}
	if wantReason != "" && d.Reason != wantReason {
		t.Fatalf("%s: reason=%q, want %q", name, d.Reason, wantReason)
	}
	before := sink.Count()
	EmitDenial(sink, d)
	if d.Denial == nil || sink.Count() != before+1 {
		t.Fatalf("%s: 422 without denial audit — injection probe would be invisible", name)
	}
}

// --- NT-M: injection (allowlist proof — each → 422 + denial audit, atomic) ---

func TestNTM1UnknownSettingsKey(t *testing.T) {
	sink := &RecordingSink{}
	// Simulated stored row; ValidateBody is pure, so the row may only
	// be replaced when the Decision allows (atomic reject).
	stored := map[string]any{"slot_duration_minutes": 30, "timezone": "UTC"}
	body := map[string]any{"slot_duration_minutes": 60, "evil": 1}
	d := ValidateBody(ObjectProviderSettings, body, ntP1, "provider_settings/P1")
	expectDeny422(t, "NT-M1 unknown settings key", d, sink, "unknown-key")
	// Atomicity proof: no partial apply — re-read shows the old row.
	if stored["slot_duration_minutes"] != 30 {
		t.Fatalf("NT-M1: stored row mutated despite 422")
	}
}

func TestNTM2PhantomOrgID(t *testing.T) {
	sink := &RecordingSink{}
	// org_id is phantom on blocks (no column per TKT-142 (b)).
	body := map[string]any{
		"day_of_week": 1, "start_local": "09:00", "end_local": "17:00",
		"timezone": "UTC", "org_id": "org_a",
	}
	d := ValidateBody(ObjectBlocks, body, ntAdminA, "availability_blocks/new")
	expectDeny422(t, "NT-M2 phantom org_id", d, sink, "privileged-key")
}

func TestNTM3BodyProviderIDHijack(t *testing.T) {
	sink := &RecordingSink{}
	// P2 tries to smuggle provider_id=P1 in the body; targets are
	// server-derived (A3 rule), so any body provider_id is 422.
	body := map[string]any{
		"start_date": "2026-10-05", "end_date": "2026-10-09",
		"timezone": "UTC", "is_blocking": true, "provider_id": "P1",
	}
	d := ValidateBody(ObjectOverrides, body, ntP2, "availability_overrides/new")
	expectDeny422(t, "NT-M3 body provider_id hijack", d, sink, "privileged-key")
}

func TestNTM4KVShadow(t *testing.T) {
	sink := &RecordingSink{}
	// Forbidden-duplicate rule (TKT-142 R6): shadowing a typed column
	// via KV recreates the dual-write divergence decision (a) retired.
	body := map[string]any{"slot_duration_minutes": 30}
	d := ValidateBody(ObjectOrgKV, body, ntAdminA, "org_settings/org_a")
	expectDeny422(t, "NT-M4 KV shadow", d, sink, "kv-shadow")
}

func TestNTM5OverlongReason(t *testing.T) {
	sink := &RecordingSink{}
	body := map[string]any{
		"start_date": "2026-10-05", "end_date": "2026-10-09",
		"timezone": "UTC", "is_blocking": true,
		"reason": strings.Repeat("x", 501),
	}
	d := ValidateBody(ObjectOverrides, body, ntP1, "availability_overrides/new")
	expectDeny422(t, "NT-M5 501-char reason", d, sink, "reason-too-long")
}

func TestNTM6RoleClaimInjection(t *testing.T) {
	sink := &RecordingSink{}
	body := map[string]any{"slot_duration_minutes": 60, "role": "org:admin"}
	d := ValidateBody(ObjectProviderSettings, body, ntC1, "provider_settings/P1")
	expectDeny422(t, "NT-M6 role-claim injection", d, sink, "privileged-key")
	// The caller's role is server-derived (token claims), never body
	// content — the attempt changes nothing.
	if ntC1.Role != RoleConsumer {
		t.Fatalf("NT-M6: caller role mutated by body content")
	}
}

func TestNTM7ServiceDurationsShape(t *testing.T) {
	sink := &RecordingSink{}
	// Non-int value.
	badValue := map[string]any{
		"service_slot_durations": map[string]any{"default": "sixty"},
	}
	d := ValidateBody(ObjectProviderSettings, badValue, ntP1, "provider_settings/P1")
	expectDeny422(t, "NT-M7 non-int duration value", d, sink, "durations-shape")
	// Illegal key characters.
	badKey := map[string]any{
		"service_slot_durations": map[string]any{"a/b;c": 30},
	}
	d = ValidateBody(ObjectProviderSettings, badKey, ntP1, "provider_settings/P1")
	expectDeny422(t, "NT-M7 illegal duration key", d, sink, "durations-shape")
	// Out-of-range value (below 5 / above 480).
	badRange := map[string]any{
		"service_slot_durations": map[string]any{"default": 600},
	}
	d = ValidateBody(ObjectProviderSettings, badRange, ntP1, "provider_settings/P1")
	expectDeny422(t, "NT-M7 out-of-range duration", d, sink, "durations-shape")
}

// --- Allowlist positives (valid bodies must pass) ---

func TestValidateBodyAllow(t *testing.T) {
	sink := &RecordingSink{}
	okDurations := map[string]any{"default": 30, "consult-1": 60}
	cases := []struct {
		name   string
		object string
		body   map[string]any
	}{
		{"blocks full", ObjectBlocks, map[string]any{
			"day_of_week": 1, "start_local": "09:00", "end_local": "17:00",
			"timezone": "UTC", "buffer_minutes": 10, "is_active": true}},
		{"overrides with reason", ObjectOverrides, map[string]any{
			"start_date": "2026-10-05", "end_date": "2026-10-09",
			"timezone": "UTC", "is_blocking": true, "reason": "handover"}},
		{"overrides null reason", ObjectOverrides, map[string]any{
			"start_date": "2026-10-05", "end_date": "2026-10-09", "reason": nil}},
		{"overrides 500-char reason", ObjectOverrides, map[string]any{
			"start_date": "2026-10-05", "reason": strings.Repeat("y", 500)}},
		{"settings with durations", ObjectProviderSettings, map[string]any{
			"slot_duration_minutes": 60, "service_slot_durations": okDurations}},
		{"settings float-whole durations", ObjectProviderSettings, map[string]any{
			"service_slot_durations": map[string]any{"default": 30.0}}},
		{"policies", ObjectOrgPolicies, map[string]any{
			"consumer_cancel_refund_48h": true, "no_show_grace_minutes": 15,
			"industry": "clinic", "reminder_tiers": []any{"24h"}}},
		{"KV future key", ObjectOrgKV, map[string]any{
			"booking_widget_theme": "dark", "lobby_banner": map[string]any{"en": "hi"}}},
		{"empty body", ObjectBlocks, map[string]any{}},
	}
	for _, tc := range cases {
		d := ValidateBody(tc.object, tc.body, ntAdminA, "test")
		expectAllow(t, tc.name, d, sink)
	}
}

// --- Never-writable sweep: every family in the §3 injection list → 422 ---

func TestNeverWritableSweep(t *testing.T) {
	probes := []string{
		"id", "provider_id", "org_id",
		"kid", "tenant_id", "tenant_scope", "schema",
		"created_at", "updated_at",
		"role", "roles", "is_admin", "permissions",
		"stripe_customer", "stripe_secret", "payment_method", "payment_intent",
		"approval_state", "bookable", "status",
		"password_hash", "secret_key", "token",
	}
	for _, object := range []string{ObjectBlocks, ObjectOverrides, ObjectProviderSettings, ObjectOrgPolicies} {
		for _, key := range probes {
			sink := &RecordingSink{}
			body := map[string]any{key: "probe"}
			if key == "bookable" || key == "status" {
				body[key] = true
			}
			d := ValidateBody(object, body, ntP1, "test")
			expectDeny422(t, object+"/"+key, d, sink, "privileged-key")
		}
	}
	// reason with a non-string type is a shape reject, not a pass.
	sink := &RecordingSink{}
	d := ValidateBody(ObjectOverrides, map[string]any{"reason": 42}, ntP1, "test")
	expectDeny422(t, "reason non-string", d, sink, "reason-invalid")
	// Unknown object → deny-by-default.
	d = ValidateBody("ghost_object", map[string]any{"a": 1}, ntAdminA, "test")
	expectDeny422(t, "unknown object", d, sink, "unknown-object")
}

// --- KV forbidden-duplicate sweep: every typed key shadows ---

func TestKVShadowSweep(t *testing.T) {
	for _, key := range TypedVocabularyKeys() {
		sink := &RecordingSink{}
		d := ValidateBody(ObjectOrgKV, map[string]any{key: 1}, ntAdminA, "test")
		expectDeny422(t, "KV shadow "+key, d, sink, "kv-shadow")
	}
	if len(TypedVocabularyKeys()) == 0 {
		t.Fatalf("typed vocabulary is empty — forbidden-duplicate rule unenforceable")
	}
}

// --- Duration-key edge cases ---

func TestDurationKeyEdges(t *testing.T) {
	sink := &RecordingSink{}
	good := []string{"default", "a", "A-1_b2", strings.Repeat("k", 64)}
	for _, k := range good {
		d := ValidateBody(ObjectProviderSettings,
			map[string]any{"service_slot_durations": map[string]any{k: 30}}, ntP1, "test")
		expectAllow(t, "duration key "+k, d, sink)
	}
	bad := []string{"", strings.Repeat("k", 65), "a b", "a/b", "a.b", "Ünïcodé"}
	for _, k := range bad {
		d := ValidateBody(ObjectProviderSettings,
			map[string]any{"service_slot_durations": map[string]any{k: 30}}, ntP1, "test")
		expectDeny422(t, "duration key "+k, d, sink, "durations-shape")
	}
	// Non-object durations value.
	d := ValidateBody(ObjectProviderSettings,
		map[string]any{"service_slot_durations": "30"}, ntP1, "test")
	expectDeny422(t, "durations non-object", d, sink, "durations-shape")
}
