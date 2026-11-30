package observability

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Span attribute keys. The allow-list is deliberately tiny: the log-safe
// kid plus scope labels only (TKT-106f Implementation details;
// crypto-layers.md §4 and §5). Key bytes, wrapped DEKs, blind-index
// values, plaintext PII, raw NL query, and PII-filtered text are banned
// from every span-setting call across all runtime boundaries (N→P→G).
const (
	// SpanNameStage is the span name for one pipeline stage boundary.
	SpanNameStage = "pipeline.stage"

	// AttrKID is the log-safe key identifier attribute. It is a
	// reference, never key material.
	AttrKID = "kid"

	// AttrScopePrefix prefixes each scope label attribute.
	AttrScopePrefix = "scope."
)

// SpanAttributes renders the allow-listed attributes for a record: the
// kid plus one attribute per scope label. It is the ONLY attribute
// builder in this package, so a caller cannot widen the span allow-list
// without changing this function — and this function has no input that
// could carry key material or query content.
func SpanAttributes(rec StageRecord) []attribute.KeyValue {
	attrs := make([]attribute.KeyValue, 0, 1+len(rec.ScopeLabels))
	attrs = append(attrs, attribute.String(AttrKID, rec.KID))
	for _, k := range rec.ScopeKeys() {
		attrs = append(attrs, attribute.String(AttrScopePrefix+k, rec.ScopeLabels[k]))
	}
	return attrs
}

// StartStageSpan starts a span for one stage boundary and sets the
// allow-listed span attributes. Spans cross every runtime boundary
// (N→P→G) carrying only this allow-list.
//
// A nil tracer would panic inside the OpenTelemetry API, so callers pass
// a tracer from a configured provider; the global provider returns a
// no-op tracer when unset, which keeps the pipeline running without a
// collector.
func StartStageSpan(ctx context.Context, tracer trace.Tracer, rec StageRecord) (context.Context, trace.Span) {
	ctx, span := tracer.Start(ctx, SpanNameStage, trace.WithSpanKind(trace.SpanKindInternal))
	span.SetAttributes(SpanAttributes(rec)...)
	return ctx, span
}
