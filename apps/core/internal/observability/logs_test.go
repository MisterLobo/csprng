package observability

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestHashVectorDeterministic(t *testing.T) {
	a := HashVector([]int32{1, 2, 3})
	b := HashVector([]int32{1, 2, 3})
	if a != b {
		t.Fatalf("HashVector is not deterministic: %q != %q", a, b)
	}
	if len(a) != 64 {
		t.Fatalf("HashVector length = %d, want 64 hex chars", len(a))
	}
	if HashVector([]int32{3, 2, 1}) == a {
		t.Fatal("HashVector did not distinguish different vectors")
	}
}

func TestLogHashedVectorEmitsOnlyHash(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := StageRecord{
		KID:         "tenant/t_9f3k/org/o_7q2m/booking/v3",
		ScopeLabels: map[string]string{"purpose": "booking"},
	}
	LogHashedVector(logger, rec, HashVector([]int32{9, 9, 9}))
	out := buf.String()
	if !strings.Contains(out, "vector_hash") {
		t.Errorf("debug vector log missing vector_hash: %s", out)
	}
	if !strings.Contains(out, rec.KID) {
		t.Errorf("debug vector log missing kid: %s", out)
	}
	if strings.Contains(out, "[9 9 9]") {
		t.Errorf("debug vector log leaked the raw vector: %s", out)
	}
}

func TestLogStageBoundaryEmitsPinnedKeys(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	rec := StageRecord{
		StageName:         "stage_5_availability",
		TenantID:          "t_9f3k",
		EnvelopeHash:      "abc",
		CandidateCountIn:  100,
		CandidateCountOut: 20,
		RubricVersion:     "v3",
		StageDurationMs:   12,
		KID:               "kid-1",
	}
	LogStageBoundary(logger, rec)
	out := buf.String()
	for _, want := range []string{KeyStageName, KeyTenantID, KeyEnvelopeHash, KeyCandidateCountIn, KeyCandidateCountOut, KeyRubricVersion, KeyStageDurationMs, KeyKID} {
		if !strings.Contains(out, want) {
			t.Errorf("stage boundary log missing %q: %s", want, out)
		}
	}
}
