// Sudo grant/deny audit tests (TKT-227 AC6/AC10/AC11/AC12): emission via
// the TKT-126 AuditLogger surface, generic denies (no oracle), no key
// material or PII in any row, and Verify green on sudo rows.
package audit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var sudoT0 = time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)

func openSudoAuditDB(t *testing.T) (*SQLAuditLogger, *fakeAuditState) {
	t.Helper()
	db, st := openFakeAuditDB(t)
	tr := newFakeTransitSigner(0x2A)
	logger := &SQLAuditLogger{db: db, transit: tr, slug: "acme"}
	return logger, st
}

func sudoTestActor() Actor {
	return Actor{Type: ActorTypeUser, ID: "fp-9f3k-session-opaque"}
}

func sudoTestParams() SudoEventParams {
	return SudoEventParams{
		Arm:           "passkey-prf",
		Tier:          "tier-2",
		SudoExpiresAt: sudoT0.Add(15 * time.Minute),
		SessionFP:     "sess-fp-opaque-001",
	}
}

// AC6: sudo grant and deny events emit via the TKT-126 sink in the
// sudo.* namespace, carrying arm + tier + expiry.
func TestSudoAuditEmission(t *testing.T) {
	ctx := context.Background()
	logger, st := openSudoAuditDB(t)
	p := sudoTestParams()

	if err := EmitSudoGranted(ctx, logger, sudoTestActor(), p); err != nil {
		t.Fatalf("EmitSudoGranted: %v", err)
	}
	denyP := p
	denyP.Arm = "opaque-relogin"
	denyP.Tier = "tier-3"
	if err := EmitSudoDenied(ctx, logger, sudoTestActor(), denyP); err != nil {
		t.Fatalf("EmitSudoDenied: %v", err)
	}
	if err := EmitSudoAccessDenied(ctx, logger, sudoTestActor(), p); err != nil {
		t.Fatalf("EmitSudoAccessDenied: %v", err)
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.records) != 3 {
		t.Fatalf("want 3 sudo audit rows, got %d", len(st.records))
	}
	actions := map[string]int{}
	for _, row := range st.records {
		action, _ := row.cols[1].(string)
		actions[action]++
		// Metadata is cols[13] (INSERT order: version, action,
		// actor_type, actor_id, actor_ip_hash, session_id,
		// resource_type, resource_id, outcome, failure_reason,
		// envelope_hash, rubric_version, stage, metadata, ...).
		mdRaw := string(row.cols[13].([]byte))
		var md map[string]interface{}
		if err := json.Unmarshal([]byte(mdRaw), &md); err != nil {
			t.Fatalf("metadata not JSON: %v", err)
		}
		for _, k := range []string{"arm", "tier", "sudo_expires_at"} {
			if _, ok := md[k]; !ok {
				t.Fatalf("sudo row metadata missing %q: %s", k, mdRaw)
			}
		}
		if len(md) != 3 {
			t.Fatalf("sudo row metadata must carry exactly arm+tier+expiry, got %s", mdRaw)
		}
	}
	if actions[ActionSudoGranted] != 1 || actions[ActionSudoDenied] != 1 || actions[ActionSudoAccessDenied] != 1 {
		t.Fatalf("sudo.* namespace actions wrong: %v", actions)
	}
	// Nil logger fails closed with zero writes.
	st2count := len(st.records)
	if err := EmitSudoDenied(ctx, nil, sudoTestActor(), p); err == nil {
		t.Fatalf("nil logger must fail closed")
	}
	if len(st.records) != st2count {
		t.Fatalf("failed emit must write nothing (no partial write)")
	}
	// Unknown arm/tier emit nothing.
	bad := p
	bad.Arm = "sms-otp"
	if err := EmitSudoGranted(ctx, logger, sudoTestActor(), bad); err == nil {
		t.Fatalf("unknown arm must be rejected with zero writes")
	}
	if len(st.records) != st2count {
		t.Fatalf("rejected emit must write nothing")
	}
}

// AC10: denies audited generic — deny rows carry ONLY the generic
// reason; specific-failure causes appear nowhere. The emitters take no
// reason parameter, so no call shape can express one.
func TestSudoDenyRowsGeneric(t *testing.T) {
	ctx := context.Background()
	logger, st := openSudoAuditDB(t)

	// Deny for every cause class — expired-looking, wrong-credential,
	// tampered, rate-limited, CSRF — all through the same call shape.
	for _, p := range []SudoEventParams{
		sudoTestParams(),
		{Arm: "opaque-relogin", Tier: "tier-3", SudoExpiresAt: sudoT0.Add(-time.Minute), SessionFP: "sess-fp-opaque-002"},
		{Arm: "passkey-prf", Tier: "tier-2", SudoExpiresAt: sudoT0.Add(time.Minute), SessionFP: "sess-fp-opaque-003"},
	} {
		if err := EmitSudoDenied(ctx, logger, sudoTestActor(), p); err != nil {
			t.Fatalf("EmitSudoDenied: %v", err)
		}
		if err := EmitSudoAccessDenied(ctx, logger, sudoTestActor(), p); err != nil {
			t.Fatalf("EmitSudoAccessDenied: %v", err)
		}
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	specificCauses := []string{
		"expired", "wrong-credential", "wrong-cred", "invalid-proof",
		"tampered", "rate-limit", "rate_limit", "ratelimit",
		"csrf", "bad-password", "mismatch",
	}
	for _, row := range st.records {
		reason, _ := row.cols[9].(string) // failure_reason
		if reason != SudoGenericDenyReason {
			t.Fatalf("deny row failure_reason = %q, want generic %q", reason, SudoGenericDenyReason)
		}
		blob := ""
		for _, c := range row.cols {
			blob += "\x00" + stringifyAuditValue(c)
		}
		lower := strings.ToLower(blob)
		for _, cause := range specificCauses {
			if strings.Contains(lower, cause) {
				t.Fatalf("deny row leaks specific cause %q in row blob", cause)
			}
		}
	}
}

func stringifyAuditValue(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return ""
	}
}

// AC11: no key material or PII in any sudo audit row — probe over the
// full emitted corpus exits with no hits.
func TestSudoAuditNoKeyMaterialOrPII(t *testing.T) {
	ctx := context.Background()
	logger, st := openSudoAuditDB(t)
	p := sudoTestParams()

	if err := EmitSudoGranted(ctx, logger, sudoTestActor(), p); err != nil {
		t.Fatalf("EmitSudoGranted: %v", err)
	}
	if err := EmitSudoDenied(ctx, logger, sudoTestActor(), p); err != nil {
		t.Fatalf("EmitSudoDenied: %v", err)
	}
	if err := EmitSudoAccessDenied(ctx, logger, sudoTestActor(), p); err != nil {
		t.Fatalf("EmitSudoAccessDenied: %v", err)
	}

	patterns := []string{
		"-----BEGIN", "dek", "wrapped", "rootkek", "root_kek",
		"password", "opaque-secret", "prf-output", "key_bytes",
		"@example.", "@test.", "alice@", "ssn", "card_number",
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, row := range st.records {
		blob := ""
		for _, c := range row.cols {
			blob += "\x00" + stringifyAuditValue(c)
		}
		lower := strings.ToLower(blob)
		for _, pat := range patterns {
			if strings.Contains(lower, strings.ToLower(pat)) {
				t.Fatalf("sudo audit row carries forbidden pattern %q", pat)
			}
		}
	}
	// Email-shaped actor ids are refused at the emitter (never reach rows).
	badActor := Actor{Type: ActorTypeUser, ID: "alice@example.com"}
	before := len(st.records)
	if err := EmitSudoGranted(ctx, logger, badActor, p); err == nil {
		t.Fatalf("email-shaped actor id must be refused")
	}
	if len(st.records) != before {
		t.Fatalf("refused actor must write nothing")
	}
}

// AC12: audit-verify green on sudo rows — sign → Verify true.
func TestSudoAuditVerify(t *testing.T) {
	ctx := context.Background()
	logger, st := openSudoAuditDB(t)
	p := sudoTestParams()

	if err := EmitSudoGranted(ctx, logger, sudoTestActor(), p); err != nil {
		t.Fatalf("EmitSudoGranted: %v", err)
	}
	id := onlyRecordID(t, st)
	uid, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("record id not a UUID: %v", err)
	}
	ok, err := logger.Verify(ctx, uid)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Fatalf("Verify on fresh sudo row must be true")
	}
	t.Logf("audit-verify green: sudo.step_up.granted row %s verifies (tamper-evident, signed)", id)
}
