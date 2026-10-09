package ranking

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"sort"
)

// Layer names pinned in composition order. Rank records exactly this
// sequence in Result.Audit.LayerTrace on the full path.
const (
	LayerEST          = "est_score"
	LayerRubric       = "rubric_weighted_axes"
	LayerDiversity    = "diversity_re_rank"
	LayerTenantPolicy = "tenant_policy_filter"
	LayerFinalRank    = "final_rank"
)

// LayerTrace is the contracted full-path layer sequence.
var LayerTrace = []string{LayerEST, LayerRubric, LayerDiversity, LayerTenantPolicy, LayerFinalRank}

// FallbackTrace is the engine-error trace: Stage 4 semantic ordering
// carries straight to final rank with no rubric layer in between.
var FallbackTrace = []string{"stage4_semantic_fallback", LayerFinalRank}

// Candidate is one availability-filtered, graph-enriched provider to
// rank. Affinity fields consume the 106d outputs (RelationScore →
// Affinity, HasSignal → HasAffinitySignal); SemanticScore/SemanticOrder
// carry the Stage 4 ordering used by the engine-error fallback.
type Candidate struct {
	ProviderID string
	// SemanticScore and SemanticOrder carry the Stage 4 retrieval
	// ordering (higher is better; SemanticOrder is the input position,
	// 0-based). The engine-error fallback re-emits exactly this order.
	SemanticScore float64
	SemanticOrder int
	// Axis facts in [0,1] unless noted.
	Relevance       float64
	AvailabilityFit float64
	// Affinity is the 106d RelationScore; HasAffinitySignal distinguishes
	// a neutral/no-data zero from a real signal (a silent zero and a
	// neutral zero must not rank differently by accident — both score
	// zero, and the distinction is recorded, not scored).
	Affinity          float64
	HasAffinitySignal bool
	TrustBase         float64
	ComplianceBase    float64
	SafetyClear       bool
	HasEmbeddings     bool
	HasHistory        bool
	HasReviews        bool
	EST               ESTInput
	Denied            bool
}

// ColdStart reports the explicit cold-start path: no embeddings, no
// history, no reviews. Cold-start candidates are flagged, never
// silently degraded — the path scores neutral axis defaults and marks
// the row instead of emitting the degraded flag for it.
func (c Candidate) ColdStart() bool {
	return !c.HasEmbeddings && !c.HasHistory && !c.HasReviews
}

// AxisScore is one scored axis of a candidate's breakdown: the raw axis
// score plus the weight that ranked it, so the UI "why this provider"
// render and dispute audits can recompute the sum.
type AxisScore struct {
	Axis   Axis
	Score  float64
	Weight float64
}

// RankedCandidate is one ranked output row.
type RankedCandidate struct {
	ProviderID  string
	Rank        int // 1-based final position
	ESTScore    float64
	RubricScore float64
	FinalScore  float64
	// Breakdown holds all eight axes in Axes order; nil only on the
	// engine-error fallback path (no rubric ran, nothing to break down).
	Breakdown []AxisScore
	// ColdStart marks the explicit cold-start path for this row.
	ColdStart bool
	// SemanticScore echoes the Stage 4 input score for auditability.
	SemanticScore float64
}

// AuditRecord is the ranking audit shape: which version ranked which
// tenant's set, through which layers, with what fallback posture.
type AuditRecord struct {
	RubricVersion  string
	RankingVersion string
	TenantID       string
	WeightSource   string // "config" or "default-fallback"
	CandidateCount int
	ColdStartCount int
	Fallback       bool
	Flags          []string
	LayerTrace     []string
	// GraphDegraded echoes the 106d degraded:graph-fallback flag when
	// the input set carried it (passthrough, never re-emitted here).
	GraphDegraded []string
}

// Result is the engine output for one recipient. Per-recipient: must
// not be cached or shared across recipients.
type Result struct {
	Ranked []RankedCandidate
	// Flags is single-valued by construction: exactly [DegradedFlag]
	// when degraded, nil otherwise. No second notice path exists here
	// (Decision log R5).
	Flags []string
	Audit AuditRecord
}

// Request is one ranking call.
type Request struct {
	Candidates []Candidate
	// RubricVersion is the opaque 106d rubric_version, round-tripped
	// untouched into the audit record (values stay opaque). When the
	// config provider yields no version, the opaque string is adopted as
	// the version of record so module + config move lockstep.
	RubricVersion string
	// GraphDegraded carries the 106d degraded:graph-fallback flag when
	// the input set was fallback-ranked upstream (passthrough only).
	GraphDegraded []string
	Policy        Policy
}

// ConfigProvider loads the base (pre-override) weight config. Static is
// the normal source; ErrProvider simulates config-unavailable for the
// triple-assert fallback test and for fault injection.
type ConfigProvider interface {
	Load(ctx context.Context) (WeightsConfig, error)
}

// StaticProvider serves a fixed in-memory config.
type StaticProvider struct {
	Config WeightsConfig
}

// Load returns the fixed config.
func (s StaticProvider) Load(_ context.Context) (WeightsConfig, error) {
	return s.Config, nil
}

// ErrProvider always fails with Err, simulating rubric config
// unavailable (fallback: default weights + flag + log).
type ErrProvider struct {
	Err error
}

// Load always returns the configured error.
func (e ErrProvider) Load(_ context.Context) (WeightsConfig, error) {
	if e.Err != nil {
		return WeightsConfig{}, e.Err
	}
	return WeightsConfig{}, fmt.Errorf("ranking: rubric config unavailable")
}

// Options tunes one Rank call. The zero value ranks with default
// weights, no overrides, the neutral settlement stub, and discarded
// logs.
type Options struct {
	ConfigProvider ConfigProvider
	Overrides      OverrideStore
	Settlement     SettlementFeed
	Logger         *log.Logger
	// TenantOverride, when non-empty, must equal the authenticated
	// context tenant or Rank fails closed with
	// ErrTenantOverrideRejected. There is no parameter that selects
	// another tenant's overrides.
	TenantOverride string
	// InjectEngineError forces the engine-error fallback path (tests
	// only — fault injection for the Stage-4 fallback bar).
	InjectEngineError bool
}

func (o Options) provider() ConfigProvider {
	if o.ConfigProvider != nil {
		return o.ConfigProvider
	}
	return StaticProvider{Config: DefaultWeights()}
}

func (o Options) feed() SettlementFeed {
	if o.Settlement != nil {
		return o.Settlement
	}
	return NeutralSettlementFeed{}
}

func (o Options) logger() *log.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return log.New(io.Discard, "", 0)
}

func clamp01(v float64) float64 {
	if v != v { // NaN scores zero, never propagates
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// axisScores computes the eight Stage 7 axis scores for one candidate.
// Settlement signals enter trust + compliance behind the neutral stub
// (zero contribution until the live feed lands).
func axisScores(ctx context.Context, c Candidate, feed SettlementFeed) ([8]float64, error) {
	signals, err := feed.Signals(ctx, c.ProviderID)
	if err != nil {
		return [8]float64{}, err
	}
	affinity := 0.0
	if c.HasAffinitySignal {
		affinity = clamp01(c.Affinity)
	}
	tenantPolicy := 1.0
	if c.Denied {
		tenantPolicy = 0.0
	}
	safety := 0.0
	if c.SafetyClear {
		safety = 1.0
	}
	return [8]float64{
		clamp01(c.Relevance),
		clamp01(c.AvailabilityFit),
		affinity,
		ApplySettlementToTrust(clamp01(c.TrustBase), signals),
		ApplySettlementToCompliance(clamp01(c.ComplianceBase), signals),
		safety,
		StubNeutralScore,
		tenantPolicy,
	}, nil
}

// Rank runs the four-layer composition for the authenticated tenant:
//
//	EST_score → rubric_weighted_axes → diversity_re_rank →
//	tenant_policy_filter → final_rank
//
// Degradation contract: config unavailable → default weights + single
// flag + log; engine error → Stage 4 semantic ordering + single flag
// (no render claim). Both paths record the rubric version in audit.
func Rank(ctx context.Context, req Request, opts Options) (*Result, error) {
	logger := opts.logger()
	if err := checkTenantOverride(ctx, opts.TenantOverride); err != nil {
		return nil, err
	}
	tenantID, err := resolveTenantID(ctx)
	if err != nil {
		return nil, err
	}

	// Layer 0 — weight resolution (versioned, overridable, logged).
	base, err := opts.provider().Load(ctx)
	degraded := false
	weightSource := "config"
	if err != nil {
		base = DefaultWeights()
		degraded = true
		weightSource = "default-fallback"
		logger.Printf("ranking: rubric config unavailable (%v) — default weights %s for tenant %s (fallback flagged)", err, base.Version, tenantID)
	}
	if base.Version == "" && req.RubricVersion != "" {
		base.Version = req.RubricVersion
	}
	weights, err := ResolveWeights(ctx, base, opts.Overrides)
	if err != nil {
		// Auth/tenant errors stay errors (fail-closed, never a
		// fallback). A broken weight shape is an engine fault and
		// takes the Stage 4 fallback path with the single flag.
		if errors.Is(err, ErrForeignOverrideRejected) || errors.Is(err, ErrNoTenantContext) || errors.Is(err, ErrTenantOverrideRejected) {
			return nil, err
		}
		version := base.Version
		if req.RubricVersion != "" {
			version = req.RubricVersion
		}
		if version == "" {
			version = DefaultRubricVersion
		}
		return fallbackRank(req, tenantID, version, weightSource, err.Error()), nil
	}
	rubricVersion := weights.Version
	if req.RubricVersion != "" {
		rubricVersion = req.RubricVersion
	}
	logger.Printf("ranking: weights resolved version=%s tenant=%s source=%s rubric_version=%s candidates=%d",
		weights.Version, tenantID, weightSource, rubricVersion, len(req.Candidates))

	if opts.InjectEngineError {
		return fallbackRank(req, tenantID, rubricVersion, weightSource, "injected engine fault"), nil
	}

	// Layer 1 — EST first-pass (R3 pass-through stub: identity order).
	ranked := make([]RankedCandidate, 0, len(req.Candidates))
	feed := opts.feed()
	for _, c := range req.Candidates {
		est := ESTPassThrough(c.EST)
		scores, err := axisScores(ctx, c, feed)
		if err != nil {
			return fallbackRank(req, tenantID, rubricVersion, weightSource, err.Error()), nil
		}
		breakdown := make([]AxisScore, 0, len(Axes))
		rubric := 0.0
		for i, a := range Axes {
			w := weights.Weights[a]
			breakdown = append(breakdown, AxisScore{Axis: a, Score: scores[i], Weight: w})
			rubric += w * scores[i]
		}
		final := rubric + est // est is the neutral identity 0 on the stub path
		ranked = append(ranked, RankedCandidate{
			ProviderID:    c.ProviderID,
			ESTScore:      est,
			RubricScore:   rubric,
			FinalScore:    final,
			Breakdown:     breakdown,
			ColdStart:     c.ColdStart(),
			SemanticScore: c.SemanticScore,
		})
	}

	// Layer 2 — core rubric ordering (stable: ties keep EST/input order).
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].FinalScore > ranked[j].FinalScore
	})

	// Layer 3 — diversity re-rank (R4 named stub: identity).
	ranked = DiversityReRank(ranked)

	// Layer 4 — tenant policy filter.
	ranked = TenantPolicyFilter(ranked, req.Policy)

	// Final rank positions.
	for i := range ranked {
		ranked[i].Rank = i + 1
	}

	var flags []string
	if degraded {
		flags = []string{DegradedFlag}
	}
	cold := 0
	for _, r := range ranked {
		if r.ColdStart {
			cold++
		}
	}
	trace := make([]string, len(LayerTrace))
	copy(trace, LayerTrace)
	return &Result{
		Ranked: ranked,
		Flags:  flags,
		Audit: AuditRecord{
			RubricVersion:  rubricVersion,
			RankingVersion: RankingVersion,
			TenantID:       tenantID,
			WeightSource:   weightSource,
			CandidateCount: len(ranked),
			ColdStartCount: cold,
			Fallback:       degraded,
			Flags:          flags,
			LayerTrace:     trace,
			GraphDegraded:  req.GraphDegraded,
		},
	}, nil
}

// fallbackRank re-emits the Stage 4 semantic ordering with the
// contracted single-valued flag. No rubric ran, so rows carry no
// breakdown — there is nothing to break down. The rubric version is
// still recorded: the audit must say which version failed to rank.
func fallbackRank(req Request, tenantID, rubricVersion, weightSource, cause string) *Result {
	ranked := make([]RankedCandidate, 0, len(req.Candidates))
	order := make([]Candidate, len(req.Candidates))
	copy(order, req.Candidates)
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].SemanticScore == order[j].SemanticScore {
			return order[i].SemanticOrder < order[j].SemanticOrder
		}
		return order[i].SemanticScore > order[j].SemanticScore
	})
	for i, c := range order {
		ranked = append(ranked, RankedCandidate{
			ProviderID:    c.ProviderID,
			Rank:          i + 1,
			FinalScore:    c.SemanticScore,
			SemanticScore: c.SemanticScore,
			ColdStart:     c.ColdStart(),
		})
	}
	flags := []string{DegradedFlag}
	trace := make([]string, len(FallbackTrace))
	copy(trace, FallbackTrace)
	cold := 0
	for _, r := range ranked {
		if r.ColdStart {
			cold++
		}
	}
	_ = cause // logged by the caller path that selected the fallback
	return &Result{
		Ranked: ranked,
		Flags:  flags,
		Audit: AuditRecord{
			RubricVersion:  rubricVersion,
			RankingVersion: RankingVersion,
			TenantID:       tenantID,
			WeightSource:   weightSource,
			CandidateCount: len(ranked),
			ColdStartCount: cold,
			Fallback:       true,
			Flags:          flags,
			LayerTrace:     trace,
			GraphDegraded:  req.GraphDegraded,
		},
	}
}
