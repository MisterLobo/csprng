package observability

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"
	"sync/atomic"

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

	// MetricDeniedSearchCount is the DENY-PATH counter (TKT-106v,
	// ADR-018b Deferred #3): the number of searches the authz gate
	// denied, bucketed by tenant_id and by the INTERNAL denial cause.
	//
	// The cause it buckets is the gate's own Decision.Cause — one of
	// the seven ranking.GateCause* values — never the caller-visible
	// reason, which is the single opaque value ADR-018b:47 requires.
	MetricDeniedSearchCount = "csprng.pipeline.denied_search.count"

	// PrometheusDeniedSearchCount is the name the Prometheus text
	// renders.
	//
	// Prometheus's text exposition format does not admit "." in a metric
	// name, so the OTel name is translated by replacing every "." with
	// "_" — the same translation the OTel Prometheus exporter performs
	// — and the house "_total" suffix is appended, because BOTH
	// hand-rolled Prometheus-text COUNTERS in this tree carry it
	// (csprng_availability_valkey_eviction_reset_observed_total,
	// csprng_booking_audit_denial_shed_total) and operator tooling
	// that classifies counters by that suffix would otherwise read this
	// one as a gauge.
	//
	// THE NAME IS THE EXPORTER'S NAME. A lane that installs an OTel
	// MeterProvider must not introduce a second, differently-named
	// series beside this one: the OTel Prometheus exporter would render
	// the very same string.
	PrometheusDeniedSearchCount = "csprng_pipeline_denied_search_count_total"

	// DimTenantID is the primary metric dimension. Every pipeline metric
	// carries it.
	DimTenantID = "tenant_id"

	// DimDenialCause is the INTERNAL denial cause dimension of the
	// deny-path counter. Its values are the seven ranking.GateCause*
	// constants — never the caller-visible reason.
	//
	// The cardinality is bounded by the tenant count and the seven gate
	// causes: it is never keyed on a query, an envelope or a
	// caller-supplied string.
	DimDenialCause = "denial_cause"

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
	stageLatency      metric.Float64Histogram
	candidateCount    metric.Int64Histogram
	fallbackCount     metric.Int64Counter
	deniedSearchCount metric.Int64Counter

	// deniedMu guards deniedSearch, the in-process deny-path tally.
	//
	// THE TALLY IS AUTHORITATIVE FOR THE RENDERED VALUE. No
	// MeterProvider is installed anywhere in this tree, so the OTel
	// counter above is a no-op instrument with NO reader: a
	// Prometheus-text writer cannot read an OTel counter back. The
	// tally is therefore what WritePrometheus renders, and
	// RecordDeniedSearch writes BOTH halves in one call, so they cannot
	// drift — the OTel half is unexported and written nowhere else.
	//
	// A lane that installs a MeterProvider must reconcile the two
	// halves — or retire the OTel half — and must settle the exported
	// name (the OTel Prometheus exporter renders the very same
	// csprng_pipeline_denied_search_count_total series this writer
	// renders by hand, so the two must never both be exported).
	deniedMu     sync.Mutex
	deniedSearch map[denialBucketKey]*atomic.Int64
}

// denialBucketKey identifies one (tenant_id, denial_cause) bucket of the
// in-process deny-path tally.
//
// It is a struct, not a joined string, so no bucket key can be forged by
// a caller-supplied value that happens to contain a separator.
type denialBucketKey struct {
	tenantID string
	cause    string
}

// denialSample is one rendered bucket: its key and its count at the
// moment the writer took the tally's lock.
type denialSample struct {
	key   denialBucketKey
	count int64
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
	denied, err := meter.Int64Counter(MetricDeniedSearchCount,
		metric.WithDescription("searches denied by the authz gate, by tenant_id and by the internal denial cause"))
	if err != nil {
		return nil, fmt.Errorf("observability: create %s: %w", MetricDeniedSearchCount, err)
	}
	return &Metrics{
		stageLatency:      latency,
		candidateCount:    candidates,
		fallbackCount:     fallback,
		deniedSearchCount: denied,
		deniedSearch:      map[denialBucketKey]*atomic.Int64{},
	}, nil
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

// DeniedSearchAttributes renders the deny-path counter's dimensions: the
// tenant bucket and the INTERNAL denial cause.
//
// It is exported so the bucket key is written in ONE place: a caller that
// spelled the cause dimension itself would drift from the dimension the
// counter is declared with.
//
// The cause is the gate's own internal reason (one of the seven
// ranking.GateCause* values). It never reaches the caller, whose denial
// reason is the single opaque value ADR-018b:47 requires.
func DeniedSearchAttributes(tenantID, cause string) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String(DimTenantID, tenantID),
		attribute.String(DimDenialCause, cause),
	}
}

// RecordDeniedSearch records ONE gate denial: it increments the in-process
// deny-path tally AND the OTel counter, in one call, so the two halves
// cannot drift.
//
// It is safe on a nil receiver, so an unwired metrics handle never panics
// a search.
//
// The tenant is the VERIFIED tenant G derived for itself; the cause is the
// gate's INTERNAL reason. Neither is ever taken from the request.
func (m *Metrics) RecordDeniedSearch(ctx context.Context, tenantID, cause string) {
	if m == nil {
		return
	}

	key := denialBucketKey{tenantID: tenantID, cause: cause}
	m.deniedMu.Lock()
	if m.deniedSearch == nil {
		m.deniedSearch = map[denialBucketKey]*atomic.Int64{}
	}
	bucket, ok := m.deniedSearch[key]
	if !ok {
		bucket = &atomic.Int64{}
		m.deniedSearch[key] = bucket
	}
	m.deniedMu.Unlock()
	bucket.Add(1)

	// The OTel half is the forward-compatible one: it becomes live the
	// moment a MeterProvider is installed. It is bound to the same two
	// dimensions the tally uses, so the lane that installs a provider
	// inherits the dimension shape and owes only the name
	// reconciliation (one exported series, never two).
	if m.deniedSearchCount != nil {
		m.deniedSearchCount.Add(ctx, 1, metric.WithAttributes(DeniedSearchAttributes(tenantID, cause)...))
	}
}

// WritePrometheus renders the deny-path counter in Prometheus text format.
//
// The rendered shape is the house three-line form:
//
//	# HELP <name> <description>
//	# TYPE <name> counter
//	<name>{tenant_id="<tenant>",denial_cause="<cause>"} <n>
//
// THE BUCKETS ARE RENDERED IN SORTED ORDER. The tally is a map, so its
// iteration order is random and two scrapes of the same state would
// otherwise differ. Prometheus scraping is order-insensitive, so this is a
// quality bar rather than a correctness one — but a sorted render makes
// the rendered text diffable. The house precedent is in this very package:
// StageRecord.ScopeKeys returns its keys in sorted order "without
// depending on map iteration order, which would make log output
// non-deterministic".
//
// It is safe on a nil receiver: an unwired metrics handle renders nothing
// rather than panicking a scrape.
func (m *Metrics) WritePrometheus(w io.Writer) error {
	if w == nil {
		return fmt.Errorf("observability: nil metrics writer")
	}
	if m == nil {
		return nil
	}

	m.deniedMu.Lock()
	samples := make([]denialSample, 0, len(m.deniedSearch))
	for key, bucket := range m.deniedSearch {
		if bucket == nil {
			continue
		}
		samples = append(samples, denialSample{key: key, count: bucket.Load()})
	}
	m.deniedMu.Unlock()

	sort.Slice(samples, func(i, j int) bool {
		if samples[i].key.tenantID != samples[j].key.tenantID {
			return samples[i].key.tenantID < samples[j].key.tenantID
		}
		return samples[i].key.cause < samples[j].key.cause
	})

	if _, err := fmt.Fprintf(w, "# HELP %s Searches denied by the authz gate, by tenant_id and by the internal denial cause.\n# TYPE %s counter\n",
		PrometheusDeniedSearchCount, PrometheusDeniedSearchCount); err != nil {
		return err
	}
	for _, sample := range samples {
		if _, err := fmt.Fprintf(w, "%s{tenant_id=%q,denial_cause=%q} %d\n",
			PrometheusDeniedSearchCount, sample.key.tenantID, sample.key.cause, sample.count); err != nil {
			return err
		}
	}
	return nil
}
