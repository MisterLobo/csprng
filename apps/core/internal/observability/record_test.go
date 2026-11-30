package observability

import (
	"reflect"
	"strings"
	"testing"
)

func TestStageRecordLogAttrsPinnedKeys(t *testing.T) {
	rec := StageRecord{
		StageName:         "stage_4_retrieval",
		TenantID:          "t_9f3k",
		EnvelopeHash:      "abc123",
		CandidateCountIn:  100,
		CandidateCountOut: 20,
		RubricVersion:     "v3",
		StageDurationMs:   42,
		KID:               "tenant/t_9f3k/org/o_7q2m/booking/v3",
		ScopeLabels:       map[string]string{"purpose": "booking"},
	}
	pairs := rec.LogAttrs()
	if len(pairs)%2 != 0 {
		t.Fatalf("LogAttrs returned an odd number of values: %d", len(pairs))
	}
	keys := map[string]bool{}
	for i := 0; i < len(pairs); i += 2 {
		k, ok := pairs[i].(string)
		if !ok {
			t.Fatalf("LogAttrs key %d is %T, want string", i, pairs[i])
		}
		keys[k] = true
	}
	for _, want := range []string{
		KeyStageName, KeyTenantID, KeyEnvelopeHash, KeyCandidateCountIn,
		KeyCandidateCountOut, KeyRubricVersion, KeyStageDurationMs, KeyKID,
		KeyScopeLabels,
	} {
		if !keys[want] {
			t.Errorf("LogAttrs missing pinned key %q", want)
		}
	}
	// The record must never emit a banned key, even if a caller adds
	// scope labels with hostile names — LogAttrs only emits the fixed
	// allow-list plus the scope_labels map as one value.
	for _, banned := range []string{"query", "query_text", "raw_query", "pii", "key_bytes", "wrapped_dek", "blind_index", "plaintext_pii"} {
		if keys[banned] {
			t.Errorf("LogAttrs emitted banned key %q", banned)
		}
	}
}

func TestStageRecordHasNoBannedFields(t *testing.T) {
	rt := reflect.TypeOf(StageRecord{})
	banned := []string{"query", "pii", "key", "dek", "blind", "plaintext"}
	for i := 0; i < rt.NumField(); i++ {
		name := strings.ToLower(rt.Field(i).Name)
		for _, b := range banned {
			if strings.Contains(name, b) {
				t.Errorf("StageRecord field %q contains banned term %q — the record layout is the privacy boundary", rt.Field(i).Name, b)
			}
		}
	}
}

func TestNewStageRecordRejectsEmptyTenant(t *testing.T) {
	if _, err := NewStageRecord("stage_4", "", "h", 1, 1); err == nil {
		t.Fatal("expected error for empty tenant id")
	}
	if _, err := NewStageRecord("", "t1", "h", 1, 1); err == nil {
		t.Fatal("expected error for empty stage name")
	}
	rec, err := NewStageRecord("stage_4", "t1", "h", 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.TenantID != "t1" || rec.StageName != "stage_4" {
		t.Fatalf("unexpected record: %+v", rec)
	}
}
