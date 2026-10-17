package observability

import (
	"testing"

	"go.opentelemetry.io/otel"
)

func TestFallbackAttributesRequiredDimensions(t *testing.T) {
	required := FallbackAttributes("t_9f3k", "v3", true, "")
	got := map[string]bool{}
	for _, kv := range required {
		got[string(kv.Key)] = true
	}
	for _, want := range []string{DimTenantID, DimGraphFallback, DimRubricVersion} {
		if !got[want] {
			t.Errorf("FallbackAttributes missing required dimension %q", want)
		}
	}
	if got[DimEnvelopeHash] {
		t.Errorf("envelope_hash must be optional, not present when empty")
	}

	optional := FallbackAttributes("t_9f3k", "v3", false, "deadbeef")
	ok := false
	for _, kv := range optional {
		if string(kv.Key) == DimEnvelopeHash {
			ok = true
		}
	}
	if !ok {
		t.Errorf("FallbackAttributes should include envelope_hash when supplied")
	}
}

func TestNewMetricsWithDefaultProvider(t *testing.T) {
	m, err := NewMetrics(otel.GetMeterProvider().Meter(MeterName))
	if err != nil {
		t.Fatalf("NewMetrics: %v", err)
	}
	if m == nil {
		t.Fatal("NewMetrics returned nil")
	}
	if _, err := NewMetrics(nil); err == nil {
		t.Fatal("expected error for nil meter")
	}
}

func TestRecordMethodsAreNilSafe(t *testing.T) {
	var m *Metrics
	rec := StageRecord{TenantID: "t1", StageDurationMs: 1, CandidateCountOut: 2}
	m.RecordStage(nil, rec)
	m.RecordFallback(nil, "t1", "v1", true, "")
}
