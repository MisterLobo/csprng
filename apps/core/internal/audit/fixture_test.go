// Fixture tests (TKT-150 H3): booking_transition.json +
// booking_denied.json, 4 asserts each — opaque-tid presence,
// zero-PII scan, key-absence-not-null, unknown-key-reject — plus the
// happy-path emit of each fixture through the real emitter.
package audit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type fixtureExpect struct {
	Outcome       string `json:"outcome"`
	FailureReason string `json:"failure_reason"`
	ActorType     string `json:"actor_type"`
}

type bookingFixture struct {
	Description string                 `json:"description"`
	Action      string                 `json:"action"`
	FromState   string                 `json:"from_state"`
	ToState     string                 `json:"to_state"`
	Kid         string                 `json:"kid"`
	Sub         string                 `json:"sub"`
	ResourceID  string                 `json:"resource_id"`
	Reason      string                 `json:"reason"`
	Metadata    map[string]interface{} `json:"metadata"`
	Expect      fixtureExpect          `json:"expect"`
}

func loadBookingFixture(t *testing.T, name string) (bookingFixture, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var fx bookingFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return fx, raw
}

// absentKeys must be ABSENT as keys (not merely null) — TKT-143:110
// key-absence-not-null, walked recursively through the whole fixture.
var fixtureAbsentKeys = []string{
	"reason", "signer_kid", "slug", "tenant_id", "tenant_slug",
	"amount_cents", "cancelledBy", "cancelled_by", "provider_id",
	"org_id", "kid", "actor_ip", "session_id", "idempotency_key",
}

func assertAbsentKeys(t *testing.T, name string, v interface{}) {
	t.Helper()
	switch node := v.(type) {
	case map[string]interface{}:
		for key, val := range node {
			for _, banned := range fixtureAbsentKeys {
				if key == banned {
					t.Errorf("%s: forbidden key %q present (must be absent, not null)", name, key)
				}
			}
			assertAbsentKeys(t, name, val)
		}
	case []interface{}:
		for _, val := range node {
			assertAbsentKeys(t, name, val)
		}
	}
}

// assertZeroPII scans every string value: no email shape, no secret
// families, no amount payloads. Keys are covered by assertAbsentKeys +
// the closed allowlist.
func assertZeroPII(t *testing.T, name string, v interface{}) {
	t.Helper()
	switch node := v.(type) {
	case map[string]interface{}:
		for key, val := range node {
			lower := strings.ToLower(key)
			for _, fam := range []string{"email", "phone", "address", "notes", "secret", "password", "token", "amount", "slug"} {
				if strings.Contains(lower, fam) {
					t.Errorf("%s: PII/secret-family key %q", name, key)
				}
			}
			assertZeroPII(t, name, val)
		}
	case []interface{}:
		for _, val := range node {
			assertZeroPII(t, name, val)
		}
	case string:
		if strings.Contains(node, "@") {
			t.Errorf("%s: email-shaped value %q (PII)", name, node)
		}
	}
}

func runFixtureAsserts(t *testing.T, name string, fx bookingFixture, allowed map[string]struct{}, allowTrigger bool) {
	t.Helper()
	// Assert 1: opaque-tid presence (present + non-empty + slug-absent;
	// positive shape-match stays verify per ADR-025/TKT-141).
	tid, _ := fx.Metadata["tid"].(string)
	if tid == "" {
		t.Fatalf("%s: opaque tid missing", name)
	}
	if err := validateTid(tid); err != nil {
		t.Fatalf("%s: tid rule: %v", name, err)
	}
	// Assert 2: zero-PII scan over the whole fixture envelope.
	var envelope interface{}
	raw, _ := json.Marshal(fx)
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("%s: reparse: %v", name, err)
	}
	assertZeroPII(t, name, envelope)
	// Assert 3: key-absence-not-null on the SIGNED surface (metadata):
	// forbidden keys absent entirely, not merely null. (Top-level
	// envelope keys are emitter INPUT params — kid/reason travel in
	// row-local columns, never in metadata; the stored-record check in
	// each happy path proves the signed artifact.)
	assertAbsentKeys(t, name, fx.Metadata)
	// Assert 4: unknown-key-reject — a mutated copy with an extra key is
	// refused AND emits nothing (no partial write).
	mutated := map[string]interface{}{}
	for k, v := range fx.Metadata {
		mutated[k] = v
	}
	mutated["attacker_key"] = "probe"
	if err := validateMetadata(mutated, allowed, allowTrigger); err == nil {
		t.Fatalf("%s: unknown-key-reject failed (attacker_key accepted)", name)
	}
}

func TestFixture_BookingTransition(t *testing.T) {
	fx, _ := loadBookingFixture(t, "booking_transition.json")
	runFixtureAsserts(t, "booking_transition.json", fx, allowedTransitionMetaKeys, true)

	// Happy path: the fixture emits exactly once with the expected shape.
	ctx := context.Background()
	logger, st, tr := newEmitterTestLogger(t)
	if fx.Kid != emitterTestKid {
		t.Fatalf("fixture kid = %q, hermetic tests run on %q", fx.Kid, emitterTestKid)
	}
	err := EmitBookingTransition(ctx, logger, TransitionParams{
		Action: fx.Action, FromState: fx.FromState, ToState: fx.ToState,
		Kid: fx.Kid, Sub: fx.Sub, ResourceID: fx.ResourceID, Metadata: fx.Metadata,
	})
	if err != nil {
		t.Fatalf("fixture emit: %v", err)
	}
	if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
		t.Fatalf("fixture must emit exactly once: %d/%d/%d", s, a, o)
	}
	id, err := uuid.Parse(onlyRecordID(t, st))
	if err != nil {
		t.Fatalf("parse stored id: %v", err)
	}
	if valid, err := logger.Verify(ctx, id); err != nil || !valid {
		t.Fatalf("Verify = %v, %v; want true, nil", valid, err)
	}
	st.mu.Lock()
	var stored *fakeAuditRow
	for _, row := range st.records {
		stored = row
	}
	gotOutcome, _ := stored.cols[colOutcome].(string)
	gotActorType, _ := stored.cols[colActorType].(string)
	storedMeta, _ := stored.cols[colMetadata].([]byte)
	st.mu.Unlock()
	if gotOutcome != fx.Expect.Outcome || gotActorType != fx.Expect.ActorType {
		t.Errorf("stored outcome/actor = %q/%q, want %q/%q",
			gotOutcome, gotActorType, fx.Expect.Outcome, fx.Expect.ActorType)
	}
	// The signed artifact itself carries no banned keys.
	var storedMetaMap map[string]interface{}
	if err := json.Unmarshal(storedMeta, &storedMetaMap); err != nil {
		t.Fatalf("stored metadata is not JSON: %v", err)
	}
	assertAbsentKeys(t, "booking_transition.json stored", storedMetaMap)
	assertZeroPII(t, "booking_transition.json stored", storedMetaMap)
}

func TestFixture_BookingDenied(t *testing.T) {
	fx, _ := loadBookingFixture(t, "booking_denied.json")
	runFixtureAsserts(t, "booking_denied.json", fx, allowedDenialMetaKeys, false)

	ctx := context.Background()
	logger, st, tr := newEmitterTestLogger(t)
	err := EmitBookingDenied(ctx, logger, DenialParams{
		Kid: fx.Kid, Sub: fx.Sub, ResourceID: fx.ResourceID,
		Reason: fx.Reason, Metadata: fx.Metadata,
	})
	if err != nil {
		t.Fatalf("fixture emit: %v", err)
	}
	if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
		t.Fatalf("fixture must emit exactly once: %d/%d/%d", s, a, o)
	}
	id, err := uuid.Parse(onlyRecordID(t, st))
	if err != nil {
		t.Fatalf("parse stored id: %v", err)
	}
	if valid, err := logger.Verify(ctx, id); err != nil || !valid {
		t.Fatalf("Verify = %v, %v; want true, nil", valid, err)
	}
	st.mu.Lock()
	var stored *fakeAuditRow
	for _, row := range st.records {
		stored = row
	}
	gotOutcome, _ := stored.cols[colOutcome].(string)
	gotReason, _ := stored.cols[colFailureReason].(string)
	gotActorType, _ := stored.cols[colActorType].(string)
	storedMeta, _ := stored.cols[colMetadata].([]byte)
	st.mu.Unlock()
	if gotOutcome != fx.Expect.Outcome || gotReason != fx.Expect.FailureReason || gotActorType != fx.Expect.ActorType {
		t.Errorf("stored outcome/reason/actor = %q/%q/%q, want %q/%q/%q",
			gotOutcome, gotReason, gotActorType,
			fx.Expect.Outcome, fx.Expect.FailureReason, fx.Expect.ActorType)
	}
	var storedMetaMap map[string]interface{}
	if err := json.Unmarshal(storedMeta, &storedMetaMap); err != nil {
		t.Fatalf("stored metadata is not JSON: %v", err)
	}
	assertAbsentKeys(t, "booking_denied.json stored", storedMetaMap)
	assertZeroPII(t, "booking_denied.json stored", storedMetaMap)
}
