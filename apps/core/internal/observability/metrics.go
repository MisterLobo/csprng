package observability

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metric names and dimension keys (TKT-106f Implementation details;
// search-pipeline.md §2.4).
//
// Metric cardinality is constrained by tenant_id bucketing. There is
// deliberately no query-hash dimension anywhere in this package: a
// query-hash-only metric key would leak query content into
// observability, and a key that omits the tenant would allow
// cross-tenant bleed.
const (
	// MeterName is the instrumenting-scope name for pipeline metrics.
	MeterName = "csprng.core.pipeline"

	// MetricStageLatencyMs is the per-stage latency histogram, bucketed
	// by tenant_id as the primary dimension.
	MetricStageLatencyMs = "csprng.pipeline.stage.latency_ms"

	// MetricCandidateCount is the candidate set size trajectory
	// histogram, bucketed by tenant_id.
	MetricCandidateCount = "csprng.pipeline.candidates"

	// MetricFallbackCount is the fallback invocation count counter. Its
	// required dimensions are tenant_id (bucket), graph_fallback (bool
	// flag) and rubric_version (string); envelope_hash is an optional
	// dimension. The graph_fallback + rubric_version pair is what makes a
	// disputed search reconstructible: which ranked set was degraded and
	// which rubric version ranked it (ADR-018a, commit c847e39).
	MetricFallbackCount = "csprng.pipeline.fallback.count"

	// DimTenantID is the primary metric dimension. Every pipeline metric
	// carries it.
	DimTenantID = "tenant_id"

	// DimGraphFallback is the required graph-fallback boolean flag
	// dimension of the fallback-count metric.
	DimGraphFallback = "graph_fallback"

	// DimRubricVersion is the required opaque rubric-version dimension of
	// the fallback-count metric. Values stay opaque.
	DimRubricVersion = "rubric_version"

	// DimEnvelopeHash is the optional envelope-hash dimension. It is
	// permitted only alongside the tenant bucket, never on its own.
	DimEnvelopeHash = "envelope_hash"
)

// Metrics holds the pipeline instruments. The zero value is not usable;
// construct one with NewMetrics.
type Metrics struct {
	stageLatency   metric.Float64Histogram
	candidateCount metric.Int64Histogram
	fallbackCount  metric.Int64Counter
}

// NewMetrics builds the pipeline instruments on meter. A meter from the
// global provider is a no-op when no SDK is configured, so construction
// never requires a live collector.
func NewMetrics(meter metric.Meter) (*Metrics, error) {
	if meter == nil {
		return nil, fmt.Errorf("observability: NewMetrics requires a non-nil meter")
	}
	latency, err := meter.Float64Histogram(MetricStageLatencyMs,
		metric.WithUnit("ms"),
		metric.WithDescription("per-stage search pipeline latency, bucketed by tenant_id"))
	if err != nil {
		return nil, fmt.Errorf("observability: create %s: %w", MetricStageLatencyMs, err)
	}
	candidates, err := meter.Int64Histogram(MetricCandidateCount,
		metric.WithDescription("per-stage candidate set size trajectory, bucketed by tenant_id"))
	if err != nil {
		return nil, fmt.Errorf("observability: create %s: %w", MetricCandidateCount, err)
	}
	fallback, err := meter.Int64Counter(MetricFallbackCount,
		metric.WithDescription("fallback invocation count by tenant_id, graph_fallback and rubric_version"))
	if err != nil {
		return nil, fmt.Errorf("observability: create %s: %w", MetricFallbackCount, err)
	}
	return &Metrics{stageLatency: latency, candidateCount: candidates, fallbackCount: fallback}, nil
}

// TenantAttributes is the mandatory tenant bucket carried by every
// pipeline metric. It is exported so instrument builders elsewhere use
// the same dimension key rather than a drifting literal.
func TenantAttributes(tenantID string) []attribute.KeyValue {
	return []attribute.KeyValue{attribute.String(DimTenantID, tenantID)}
}

// FallbackAttributes renders the fallback-count dimensions: tenant_id,
// graph_fallback and rubric_version are always present; envelope_hash is
// appended only when supplied (optional dimension).
func FallbackAttributes(tenantID, rubricVersion string, graphFallback bool, envelopeHash string) []attribute.KeyValue {
	attrs := []attribute.KeyValue{
		attribute.String(DimTenantID, tenantID),
		attribute.Bool(DimGraphFallback, graphFallback),
		attribute.String(DimRubricVersion, rubricVersion),
	}
	if envelopeHash != "" {
		attrs = append(attrs, attribute.String(DimEnvelopeHash, envelopeHash))
	}
	return attrs
}

// RecordStage records one stage's latency and output candidate count.
// Both are bucketed by tenant_id only. It is safe on a nil receiver so
// an unwired metrics handle does not panic a search.
func (m *Metrics) RecordStage(ctx context.Context, rec StageRecord) {
	if m == nil {
		return
	}
	attrs := TenantAttributes(rec.TenantID)
	m.stageLatency.Record(ctx, float64(rec.StageDurationMs), metric.WithAttributes(attrs...))
	m.candidateCount.Record(ctx, int64(rec.CandidateCountOut), metric.WithAttributes(attrs...))
}

// RecordFallback increments the fallback invocation count with its
// required dimensions. It is safe on a nil receiver.
func (m *Metrics) RecordFallback(ctx context.Context, tenantID, rubricVersion string, graphFallback bool, envelopeHash string) {
	if m == nil {
		return
	}
	m.fallbackCount.Add(ctx, 1, metric.WithAttributes(FallbackAttributes(tenantID, rubricVersion, graphFallback, envelopeHash)...))
}
