package enrich

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/graph"
)

// benchQuerier serves immediate mixed-signal rows: the bench measures
// module orchestration overhead (fan-out, bounds, composition), not
// venue latency. End-to-end venue numbers ride the pinned
// pgtest-with-AGE venue once TKT-251 lands (follow-up for the testing
// agent); this bench stays hermetic so it runs anywhere.
type benchQuerier struct {
	fakeQuerier
}

func (q *benchQuerier) QueryPriorBookings(_ context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	q.record(tenantID)
	return 2, nil
}

func (q *benchQuerier) QuerySessionStats(_ context.Context, _ *bun.DB, tenantID, _, _ string) (*graph.SessionStats, error) {
	q.record(tenantID)
	return &graph.SessionStats{LastSession: "2026-09-30", AvgRating: 4}, nil
}

func (q *benchQuerier) QueryPreferenceMatches(_ context.Context, _ *bun.DB, tenantID, _, _ string) ([]string, error) {
	q.record(tenantID)
	return []string{"quiet"}, nil
}

func (q *benchQuerier) QueryOrgOverlap(_ context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	q.record(tenantID)
	return 1, nil
}

func (q *benchQuerier) QueryFlagCount(_ context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	q.record(tenantID)
	return 0, nil
}

// BenchmarkEnrich runs the 20-candidate module call and reports p95.
// AC11 budget: p95 below 200ms for 20 candidates.
func BenchmarkEnrich(b *testing.B) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	db := bun.NewDB(nil, pgdialect.New())
	candidates := make([]Candidate, 20)
	for i := range candidates {
		candidates[i] = Candidate{ProviderID: string(rune('a' + i))}
	}
	q := &benchQuerier{}

	b.ResetTimer()
	durations := make([]time.Duration, 0, b.N)
	for i := 0; i < b.N; i++ {
		start := time.Now()
		res, err := Enrich(ctx, db, "c-bench", candidates, "rubric-v1", Options{Querier: q})
		elapsed := time.Since(start)
		if err != nil {
			b.Fatalf("Enrich: %v", err)
		}
		if len(res.Features) != len(candidates) {
			b.Fatalf("Features has %d rows, want %d", len(res.Features), len(candidates))
		}
		durations = append(durations, elapsed)
	}
	b.StopTimer()

	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95 := durations[(len(durations)-1)*95/100]
	b.ReportMetric(float64(p95.Nanoseconds()), "p95_ns")
	b.Logf("BenchmarkEnrich 20 candidates: p95=%s over %d iters (budget 200ms)", p95, len(durations))
	if p95 > 200*time.Millisecond {
		b.Errorf("p95 %s exceeds the 200ms AC11 budget for 20 candidates", p95)
	}
}
