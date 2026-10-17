package observability

import (
	"context"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestStartStageSpanCarriesAllowListOnly(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	defer func() { _ = tp.Shutdown(context.Background()) }()

	rec := StageRecord{
		KID:         "tenant/t_9f3k/org/o_7q2m/booking/v3",
		ScopeLabels: map[string]string{"purpose": "booking"},
	}
	_, span := StartStageSpan(context.Background(), tp.Tracer("test"), rec)
	span.End()

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	got := map[string]string{}
	for _, kv := range spans[0].Attributes() {
		got[string(kv.Key)] = kv.Value.AsString()
	}
	if got[AttrKID] != rec.KID {
		t.Errorf("kid attribute = %q, want %q", got[AttrKID], rec.KID)
	}
	if got[AttrScopePrefix+"purpose"] != "booking" {
		t.Errorf("scope.purpose attribute = %q, want %q", got[AttrScopePrefix+"purpose"], "booking")
	}
	// No banned attribute may appear on the span.
	for _, banned := range []string{"key_bytes", "wrapped_dek", "blind_index", "plaintext_pii", "raw_query", "query", "pii"} {
		if _, ok := got[banned]; ok {
			t.Errorf("span carried banned attribute %q", banned)
		}
	}
	if len(got) != 2 {
		t.Errorf("span carried %d attributes, want exactly kid + one scope label: %v", len(got), got)
	}
}
