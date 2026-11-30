package observability

import (
	"bytes"
	"context"
	"strings"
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

// TestWritePrometheusRendersDeniedSearchCounter proves the deny-path
// counter's Prometheus rendering (TKT-106v).
//
// The assertion is on the RENDERED TEXT, not on an internal counter: the
// rendered line is the contract an operator's scrape sees. It pins
//
//	# HELP csprng_pipeline_denied_search_count_total ...
//	# TYPE csprng_pipeline_denied_search_count_total counter
//	csprng_pipeline_denied_search_count_total{tenant_id="<tenant>",denial_cause="<cause>"} <n>
//
// and the two dimensions are the ones the counter is declared with: the
// repo's EXISTING tenant_id key and the internal denial cause.
func TestWritePrometheusRendersDeniedSearchCounter(t *testing.T) {
	m, err := NewMetrics(otel.GetMeterProvider().Meter(MeterName))
	if err != nil {
		t.Fatalf("NewMetrics: %v", err)
	}

	m.RecordDeniedSearch(context.Background(), "t_9f3k", "tenant_scope_mismatch")
	m.RecordDeniedSearch(context.Background(), "t_9f3k", "tenant_scope_mismatch")
	m.RecordDeniedSearch(context.Background(), "t_9f3k", "empty_tenant_schema")

	var buf bytes.Buffer
	if err := m.WritePrometheus(&buf); err != nil {
		t.Fatalf("WritePrometheus: %v", err)
	}
	got := buf.String()

	if !strings.Contains(got, "# HELP "+PrometheusDeniedSearchCount+" ") {
		t.Errorf("rendered text must carry the house # HELP line, got:\n%s", got)
	}
	if !strings.Contains(got, "# TYPE "+PrometheusDeniedSearchCount+" counter\n") {
		t.Errorf("rendered text must carry the house # TYPE line, got:\n%s", got)
	}

	wantLine := PrometheusDeniedSearchCount + `{tenant_id="t_9f3k",denial_cause="tenant_scope_mismatch"} 2` + "\n"
	if !strings.Contains(got, wantLine) {
		t.Errorf("rendered text must carry the exact sample line %q, got:\n%s", wantLine, got)
	}

	// The buckets render in SORTED order (cause ascends within the
	// tenant), so two scrapes of the same state are byte-identical.
	first := strings.Index(got, `denial_cause="empty_tenant_schema"`)
	second := strings.Index(got, `denial_cause="tenant_scope_mismatch"`)
	if first < 0 || second < 0 {
		t.Fatalf("both buckets must be rendered, got:\n%s", got)
	}
	if first > second {
		t.Errorf("buckets must render in sorted order, got:\n%s", got)
	}

	// The rendered name is the Prometheus-legal translation of the OTel
	// name, with the house _total suffix.
	if PrometheusDeniedSearchCount != "csprng_pipeline_denied_search_count_total" {
		t.Errorf("rendered metric name = %q, want the pinned Prometheus name", PrometheusDeniedSearchCount)
	}
	if MetricDeniedSearchCount != "csprng.pipeline.denied_search.count" {
		t.Errorf("OTel metric name = %q, want the pinned OTel name", MetricDeniedSearchCount)
	}

	// The dimensions are the repo's EXISTING tenant key plus the cause.
	attrs := DeniedSearchAttributes("t_9f3k", "tenant_scope_mismatch")
	gotDims := map[string]string{}
	for _, kv := range attrs {
		gotDims[string(kv.Key)] = kv.Value.AsString()
	}
	if gotDims[DimTenantID] != "t_9f3k" {
		t.Errorf("tenant dimension = %q, want the verified tenant", gotDims[DimTenantID])
	}
	if gotDims[DimDenialCause] != "tenant_scope_mismatch" {
		t.Errorf("cause dimension = %q, want the internal cause", gotDims[DimDenialCause])
	}
}

// TestWritePrometheusIsNilSafe proves the writer never panics a scrape:
// an unwired handle (a nil receiver) renders nothing, and a nil writer is
// an error rather than a panic.
func TestWritePrometheusIsNilSafe(t *testing.T) {
	var m *Metrics
	var buf bytes.Buffer
	if err := m.WritePrometheus(&buf); err != nil {
		t.Fatalf("a nil receiver must not fail the write: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("a nil receiver must render nothing, got:\n%s", buf.String())
	}

	real, err := NewMetrics(otel.GetMeterProvider().Meter(MeterName))
	if err != nil {
		t.Fatalf("NewMetrics: %v", err)
	}
	if err := real.WritePrometheus(nil); err == nil {
		t.Error("a nil writer must be an error")
	}

	// A nil receiver's record method is a no-op, never a panic.
	m.RecordDeniedSearch(context.Background(), "t_9f3k", "tenant_scope_mismatch")
}
