package ranking

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
)

func testCtx(tenant string) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "test-user",
		TenantID: tenant,
	})
}

func testOptions() Options {
	return Options{
		ConfigProvider: StaticProvider{Config: DefaultWeights()},
		Settlement:     NeutralSettlementFeed{},
		Logger:         log.New(io.Discard, "", 0),
	}
}

func equalCandidate(i int) Candidate {
	return Candidate{
		ProviderID:        string(rune('a' + i)),
		SemanticScore:     float64(10 - i),
		SemanticOrder:     i,
		Relevance:         0.5,
		AvailabilityFit:   0.5,
		Affinity:          0.5,
		HasAffinitySignal: true,
		TrustBase:         0.5,
		ComplianceBase:    0.5,
		SafetyClear:       true,
		HasEmbeddings:     true,
		HasHistory:        true,
		HasReviews:        true,
	}
}

func TestRubricWeightsVersioned(t *testing.T) {
	def := DefaultWeights()
	if def.Version == "" {
		t.Fatal("default weights carry no version")
	}
	if err := validateWeights(def); err != nil {
		t.Fatalf("default weights invalid: %v", err)
	}
	custom := WeightsConfig{Version: "v9-tenant", Weights: DefaultWeights().Weights}
	got, err := ResolveWeights(testCtx("tenant-a"), custom, nil)
	if err != nil {
		t.Fatalf("ResolveWeights: %v", err)
	}
	if got.Version != "v9-tenant" {
		t.Fatalf("resolved version = %q, want %q", got.Version, "v9-tenant")
	}
}

func TestRubricWeightsTenantOverridable(t *testing.T) {
	store := &MemoryOverrideStore{Overrides: []AxisOverride{
		{TenantID: "tenant-a", Axis: AxisTrust, Weight: 0.45},
	}}
	got, err := ResolveWeights(testCtx("tenant-a"), DefaultWeights(), store)
	if err != nil {
		t.Fatalf("ResolveWeights: %v", err)
	}
	def := DefaultWeights().Weights[AxisTrust]
	if got.Weights[AxisTrust] <= def {
		t.Fatalf("override not applied: trust %v, default %v", got.Weights[AxisTrust], def)
	}
	sum := 0.0
	for _, w := range got.Weights {
		sum += w
	}
	if sum < 1-1e-9 || sum > 1+1e-9 {
		t.Fatalf("overridden weights sum to %v, want 1.0", sum)
	}
}

func TestRubricWeightsLogged(t *testing.T) {
	var buf bytes.Buffer
	opts := testOptions()
	opts.Logger = log.New(&buf, "", 0)
	req := Request{Candidates: []Candidate{equalCandidate(0)}, RubricVersion: "rv-log-1"}
	if _, err := Rank(testCtx("tenant-a"), req, opts); err != nil {
		t.Fatalf("Rank: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "weights resolved") {
		t.Fatalf("resolution not logged: %q", out)
	}
	if !strings.Contains(out, DefaultRubricVersion) {
		t.Fatalf("log missing weight version: %q", out)
	}
	if !strings.Contains(out, "tenant-a") {
		t.Fatalf("log missing tenant: %q", out)
	}
}

func TestRubricVersionRecordedInAudit(t *testing.T) {
	req := Request{Candidates: []Candidate{equalCandidate(0)}, RubricVersion: "rv-106d-opaque-1"}
	res, err := Rank(testCtx("tenant-a"), req, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	if res.Audit.RubricVersion != "rv-106d-opaque-1" {
		t.Fatalf("audit rubric_version = %q, want opaque input round-tripped", res.Audit.RubricVersion)
	}
	if res.Audit.RankingVersion != RankingVersion {
		t.Fatalf("audit ranking version = %q, want %q", res.Audit.RankingVersion, RankingVersion)
	}
}

func TestFourLayerCompositionOrder(t *testing.T) {
	cands := []Candidate{equalCandidate(0), equalCandidate(1), equalCandidate(2)}
	cands[0].Relevance = 0.9
	cands[1].Relevance = 0.5
	cands[2].Relevance = 0.1
	cands[2].Denied = true // tenant policy must remove this row last
	req := Request{
		Candidates: cands,
		Policy:     Policy{Deny: map[string]bool{"c": true}},
	}
	res, err := Rank(testCtx("tenant-a"), req, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	wantTrace := []string{LayerEST, LayerRubric, LayerDiversity, LayerTenantPolicy, LayerFinalRank}
	if strings.Join(res.Audit.LayerTrace, ">") != strings.Join(wantTrace, ">") {
		t.Fatalf("layer trace = %v, want %v", res.Audit.LayerTrace, wantTrace)
	}
	if len(res.Ranked) != 2 {
		t.Fatalf("ranked %d rows, want 2 after tenant-policy filter", len(res.Ranked))
	}
	for _, r := range res.Ranked {
		if r.ProviderID == "c" {
			t.Fatal("denied provider survived tenant_policy_filter")
		}
	}
	if res.Ranked[0].ProviderID != "a" || res.Ranked[1].ProviderID != "b" {
		t.Fatalf("rubric order wrong: %v", res.Ranked)
	}
	if res.Ranked[0].Rank != 1 || res.Ranked[1].Rank != 2 {
		t.Fatalf("final ranks not assigned: %+v", res.Ranked)
	}
}

func TestSettlementSignalsNeutralStub(t *testing.T) {
	var feed SettlementFeed = NeutralSettlementFeed{}
	sig, err := feed.Signals(context.Background(), "any-provider")
	if err != nil {
		t.Fatalf("neutral feed error: %v", err)
	}
	if sig != (SettlementSignals{}) {
		t.Fatalf("neutral feed not zero-valued: %+v", sig)
	}
	if got := ApplySettlementToTrust(0.7, sig); got != 0.7 {
		t.Fatalf("trust contribution non-zero: 0.7 -> %v", got)
	}
	if got := ApplySettlementToCompliance(0.4, sig); got != 0.4 {
		t.Fatalf("compliance contribution non-zero: 0.4 -> %v", got)
	}
	c := equalCandidate(0)
	c.TrustBase = 0.8
	c.ComplianceBase = 0.3
	res, err := Rank(testCtx("tenant-a"), Request{Candidates: []Candidate{c}}, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	byAxis := map[Axis]float64{}
	for _, b := range res.Ranked[0].Breakdown {
		byAxis[b.Axis] = b.Score
	}
	if byAxis[AxisTrust] != 0.8 || byAxis[AxisCompliance] != 0.3 {
		t.Fatalf("neutral stub moved trust/compliance: %v", byAxis)
	}
}

func TestESTPassThroughStub(t *testing.T) {
	in := ESTInput{SavedProvider: true, PriorRelationship: true, PreferenceMatch: 1, OrgMember: true}
	if got := ESTPassThrough(in); got != 0 {
		t.Fatalf("EST pass-through not identity-neutral: %v", got)
	}
	if got := ESTPassThrough(ESTInput{}); got != 0 {
		t.Fatalf("EST pass-through varies by input: %v (spec must stay uninvented)", got)
	}
	// Identity ordering contribution: equal rubric facts keep input order.
	cands := []Candidate{equalCandidate(0), equalCandidate(1), equalCandidate(2)}
	cands[0].EST = in
	res, err := Rank(testCtx("tenant-a"), Request{Candidates: cands}, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	for i, r := range res.Ranked {
		if r.ProviderID != string(rune('a'+i)) {
			t.Fatalf("EST layer reordered candidates: %v", res.Ranked)
		}
		if r.ESTScore != 0 {
			t.Fatalf("EST score non-neutral: %v", r.ESTScore)
		}
	}
}

func TestColdStartExplicitPath(t *testing.T) {
	cold := equalCandidate(0)
	cold.HasEmbeddings, cold.HasHistory, cold.HasReviews = false, false, false
	warm := equalCandidate(1)
	res, err := Rank(testCtx("tenant-a"), Request{Candidates: []Candidate{cold, warm}}, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	if len(res.Ranked) != 2 {
		t.Fatalf("cold-start candidate dropped: %d rows", len(res.Ranked))
	}
	found := false
	for _, r := range res.Ranked {
		if r.ProviderID == "a" {
			found = true
			if !r.ColdStart {
				t.Fatal("cold-start row not flagged ColdStart")
			}
		}
	}
	if !found {
		t.Fatal("cold-start row missing from results")
	}
	if res.Flags != nil {
		t.Fatalf("cold-start path emitted degraded flag %v — the path is explicit, not degraded", res.Flags)
	}
	if res.Audit.ColdStartCount != 1 {
		t.Fatalf("audit cold-start count = %d, want 1", res.Audit.ColdStartCount)
	}
}

func TestConfigUnavailableFallback(t *testing.T) {
	var buf bytes.Buffer
	opts := testOptions()
	opts.ConfigProvider = ErrProvider{}
	opts.Logger = log.New(&buf, "", 0)
	cands := []Candidate{equalCandidate(0), equalCandidate(1)}
	res, err := Rank(testCtx("tenant-a"), Request{Candidates: cands, RubricVersion: "rv-fallback-1"}, opts)
	if err != nil {
		t.Fatalf("Rank with unavailable config must fall back, got error: %v", err)
	}
	// Triple-assert, single probe: default weights + flag + log.
	def := DefaultWeights()
	for _, r := range res.Ranked {
		for _, b := range r.Breakdown {
			if b.Weight != def.Weights[b.Axis] {
				t.Fatalf("fallback weight for %q = %v, want default %v", b.Axis, b.Weight, def.Weights[b.Axis])
			}
		}
	}
	if len(res.Flags) != 1 || res.Flags[0] != DegradedFlag {
		t.Fatalf("fallback flags = %v, want single-valued [%q]", res.Flags, DegradedFlag)
	}
	if !strings.Contains(buf.String(), "fallback") {
		t.Fatalf("fallback not logged: %q", buf.String())
	}
	if res.Audit.RubricVersion != "rv-fallback-1" {
		t.Fatalf("fallback audit lost rubric version: %q", res.Audit.RubricVersion)
	}
	if !res.Audit.Fallback || res.Audit.WeightSource != "default-fallback" {
		t.Fatalf("fallback audit shape wrong: %+v", res.Audit)
	}
}

func TestEngineErrorEmitsFlag(t *testing.T) {
	// Rubric facts would order b > a, but the input (Stage 4) order is a
	// first: the fallback must re-emit input order, not rubric order.
	a := equalCandidate(0)
	a.SemanticScore = 0.9
	a.SemanticOrder = 0
	a.Relevance = 0.1
	b := equalCandidate(1)
	b.SemanticScore = 0.2
	b.SemanticOrder = 1
	b.Relevance = 0.9
	opts := testOptions()
	opts.InjectEngineError = true
	res, err := Rank(testCtx("tenant-a"), Request{
		Candidates:    []Candidate{a, b},
		RubricVersion: "rv-engine-err-1",
	}, opts)
	if err != nil {
		t.Fatalf("engine error must fall back, got error: %v", err)
	}
	if len(res.Ranked) != 2 || res.Ranked[0].ProviderID != "a" || res.Ranked[1].ProviderID != "b" {
		t.Fatalf("fallback did not preserve Stage 4 ordering: %v", res.Ranked)
	}
	if len(res.Flags) != 1 || res.Flags[0] != DegradedFlag {
		t.Fatalf("fallback flags = %v, want single-valued [%q] with no render claim", res.Flags, DegradedFlag)
	}
	if res.Audit.RubricVersion != "rv-engine-err-1" {
		t.Fatalf("fallback audit lost rubric version: %q", res.Audit.RubricVersion)
	}
	if !res.Audit.Fallback {
		t.Fatal("fallback audit not marked")
	}
	for _, r := range res.Ranked {
		if r.Breakdown != nil {
			t.Fatalf("fallback row carries a breakdown with no rubric run: %+v", r)
		}
	}
}

func TestTenantOverrideApplied(t *testing.T) {
	mk := func() []Candidate {
		a := equalCandidate(0)
		a.Relevance, a.TrustBase = 0.2, 0.9
		b := equalCandidate(1)
		b.Relevance, b.TrustBase = 0.9, 0.2
		return []Candidate{a, b}
	}
	plain, err := Rank(testCtx("tenant-a"), Request{Candidates: mk()}, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	if plain.Ranked[0].ProviderID != "b" {
		t.Fatalf("baseline order unexpected: %v (fixture assumes b first)", plain.Ranked)
	}
	opts := testOptions()
	opts.Overrides = &MemoryOverrideStore{Overrides: []AxisOverride{
		{TenantID: "tenant-a", Axis: AxisTrust, Weight: 0.60},
	}}
	over, err := Rank(testCtx("tenant-a"), Request{Candidates: mk()}, opts)
	if err != nil {
		t.Fatalf("Rank with override: %v", err)
	}
	if over.Ranked[0].ProviderID != "a" {
		t.Fatalf("tenant override did not apply: order %v", over.Ranked)
	}
}

func TestForeignOverrideRejected(t *testing.T) {
	opts := testOptions()
	opts.Overrides = &MemoryOverrideStore{Overrides: []AxisOverride{
		{TenantID: "tenant-b", Axis: AxisTrust, Weight: 0.60},
	}}
	_, err := Rank(testCtx("tenant-a"), Request{Candidates: []Candidate{equalCandidate(0)}}, opts)
	if !errors.Is(err, ErrForeignOverrideRejected) {
		t.Fatalf("foreign override must be rejected, got: %v", err)
	}
}

func TestPerAxisBreakdownShape(t *testing.T) {
	res, err := Rank(testCtx("tenant-a"), Request{Candidates: []Candidate{equalCandidate(0)}}, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	row := res.Ranked[0]
	if len(row.Breakdown) != len(Axes) {
		t.Fatalf("breakdown has %d axes, want %d", len(row.Breakdown), len(Axes))
	}
	sumW, sum := 0.0, 0.0
	for i, b := range row.Breakdown {
		if b.Axis != Axes[i] {
			t.Fatalf("breakdown[%d] axis = %q, want %q (fixed order)", i, b.Axis, Axes[i])
		}
		if b.Score < 0 || b.Score > 1 {
			t.Fatalf("axis %q score %v outside [0,1]", b.Axis, b.Score)
		}
		sumW += b.Weight
		sum += b.Weight * b.Score
	}
	if sumW < 1-1e-9 || sumW > 1+1e-9 {
		t.Fatalf("breakdown weights sum to %v, want 1.0", sumW)
	}
	if diff := sum - row.RubricScore; diff < -1e-9 || diff > 1e-9 {
		t.Fatalf("breakdown recomputes to %v, RubricScore %v", sum, row.RubricScore)
	}
}

func TestTenantContextOnlyResolution(t *testing.T) {
	if _, err := resolveTenantID(context.Background()); !errors.Is(err, ErrNoTenantContext) {
		t.Fatalf("missing context must fail closed, got: %v", err)
	}
	if _, err := Rank(context.Background(), Request{Candidates: []Candidate{equalCandidate(0)}}, testOptions()); !errors.Is(err, ErrNoTenantContext) {
		t.Fatalf("Rank without context must fail closed, got: %v", err)
	}
	opts := testOptions()
	opts.TenantOverride = "tenant-b"
	if _, err := Rank(testCtx("tenant-a"), Request{Candidates: []Candidate{equalCandidate(0)}}, opts); !errors.Is(err, ErrTenantOverrideRejected) {
		t.Fatalf("foreign tenant override must be rejected, got: %v", err)
	}
	opts.TenantOverride = "tenant-a"
	if _, err := Rank(testCtx("tenant-a"), Request{Candidates: []Candidate{equalCandidate(0)}}, opts); err != nil {
		t.Fatalf("matching tenant override must pass, got: %v", err)
	}
}

func TestOverrideReadRequiresTenantPredicate(t *testing.T) {
	// Green: the contracted read carries its tenant_id predicate.
	if err := validateOverrideQuery(OverrideSelectSQL); err != nil {
		t.Fatalf("contracted read rejected: %v", err)
	}
	if err := validateOverrideQuery((&SQLOverrideStore{}).queryText()); err != nil {
		t.Fatalf("default store query rejected: %v", err)
	}
	// Mutation-style red: planting an unpredicated override read must fail.
	planted := "SELECT tenant_id, axis, weight FROM rubric_weight_overrides"
	if err := validateOverrideQuery(planted); err == nil {
		t.Fatal("planted unpredicated override read was accepted — tenant bleed")
	}
	store := &SQLOverrideStore{Query: planted}
	if _, err := store.LoadOverrides(testCtx("tenant-a")); err == nil {
		t.Fatal("store with planted unpredicated query succeeded — must fail closed")
	}
}

func TestGraphFallbackPassthrough(t *testing.T) {
	req := Request{
		Candidates:    []Candidate{equalCandidate(0)},
		GraphDegraded: []string{"degraded:graph-fallback"},
	}
	res, err := Rank(testCtx("tenant-a"), req, testOptions())
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	if len(res.Audit.GraphDegraded) != 1 || res.Audit.GraphDegraded[0] != "degraded:graph-fallback" {
		t.Fatalf("106d flag not carried through: %v", res.Audit.GraphDegraded)
	}
	if res.Flags != nil {
		t.Fatalf("passthrough must not emit this stage's flag: %v", res.Flags)
	}
}

func BenchmarkRank(b *testing.B) {
	cands := make([]Candidate, 20)
	for i := range cands {
		cands[i] = equalCandidate(i)
		cands[i].Relevance = float64(i%10) / 10
		cands[i].Affinity = float64((i*3)%10) / 10
	}
	req := Request{Candidates: cands, RubricVersion: "rv-bench-1"}
	opts := testOptions()
	ctx := testCtx("tenant-bench")
	timings := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := time.Now()
		if _, err := Rank(ctx, req, opts); err != nil {
			b.Fatalf("Rank: %v", err)
		}
		timings = append(timings, time.Since(start))
	}
	b.StopTimer()
	sort.Slice(timings, func(i, j int) bool { return timings[i] < timings[j] })
	p95 := timings[int(float64(len(timings))*0.95)]
	if p95 >= 100*time.Millisecond {
		b.Fatalf("p95 %v exceeds 100ms budget for 20 candidates", p95)
	}
	b.ReportMetric(float64(p95.Microseconds()), "p95-us")
}
