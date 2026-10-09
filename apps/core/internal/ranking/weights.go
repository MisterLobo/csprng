package ranking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/authz"
)

// DefaultRubricVersion is the version stamp carried by DefaultWeights.
// The module build and the rubric config move lockstep via the shared
// version string: Result.Audit always records which version ranked a
// set, and callers pass the opaque 106d rubric_version through Request.
const DefaultRubricVersion = "v1"

// RankingVersion is this module's own build marker, recorded in every
// audit record next to the config version so a reader can prove which
// module build produced a ranked set.
const RankingVersion = "v1"

// Axis is one Stage 7 rubric scoring axis.
type Axis string

// Stage 7 rubric axes (search-pipeline.md Stage 7 table).
const (
	AxisRelevance    Axis = "relevance"
	AxisAvailability Axis = "availability"
	AxisAffinity     Axis = "affinity"
	AxisTrust        Axis = "trust"
	AxisCompliance   Axis = "compliance"
	AxisSafety       Axis = "safety"
	AxisDiversity    Axis = "diversity"
	AxisTenantPolicy Axis = "tenant_policy"
)

// Axes lists every axis in fixed order so breakdowns are deterministic.
var Axes = []Axis{
	AxisRelevance,
	AxisAvailability,
	AxisAffinity,
	AxisTrust,
	AxisCompliance,
	AxisSafety,
	AxisDiversity,
	AxisTenantPolicy,
}

// WeightsConfig is the versioned, tenant-overridable rubric weight set.
// Values are configuration owned by product/legal — the engine reads
// them, never defines them.
type WeightsConfig struct {
	Version string
	Weights map[Axis]float64
}

// DefaultWeights returns the pinned default weight set. Weights sum to
// exactly 1.0; every stubbed axis carries an explicit constant weight so
// the shape stays auditable while its algorithm verdict is open.
func DefaultWeights() WeightsConfig {
	return WeightsConfig{
		Version: DefaultRubricVersion,
		Weights: map[Axis]float64{
			AxisRelevance:    0.25,
			AxisAvailability: 0.10,
			AxisAffinity:     0.15,
			AxisTrust:        0.15,
			AxisCompliance:   0.10,
			AxisSafety:       0.10,
			AxisDiversity:    0.05,
			AxisTenantPolicy: 0.10,
		},
	}
}

// validateWeights asserts the config shape: every axis present, every
// weight in [0,1], weights summing to 1 within epsilon, version set.
func validateWeights(cfg WeightsConfig) error {
	if cfg.Version == "" {
		return errors.New("ranking: weights config has no version")
	}
	if len(cfg.Weights) != len(Axes) {
		return fmt.Errorf("ranking: weights cover %d axes, want %d", len(cfg.Weights), len(Axes))
	}
	sum := 0.0
	for _, a := range Axes {
		w, ok := cfg.Weights[a]
		if !ok {
			return fmt.Errorf("ranking: weights missing axis %q", string(a))
		}
		if w < 0 || w > 1 {
			return fmt.Errorf("ranking: weight for axis %q out of range: %v", string(a), w)
		}
		if w != w { // NaN guard: a NaN weight is an engine fault, never a score
			return fmt.Errorf("ranking: weight for axis %q is NaN", string(a))
		}
		sum += w
	}
	if sum < 1-1e-9 || sum > 1+1e-9 {
		return fmt.Errorf("ranking: weights sum to %v, want 1.0", sum)
	}
	return nil
}

// AxisOverride is one tenant-scoped weight override. TenantID must equal
// the authenticated context tenant — a foreign TenantID is rejected
// loudly by ResolveWeights, never applied and never silently dropped.
type AxisOverride struct {
	TenantID string
	Axis     Axis
	Weight   float64
}

// OverrideStore loads candidate weight overrides. Implementations MUST
// scope reads to the authenticated tenant (SQL text carries the
// tenant_id predicate; memory fixtures carry explicit TenantIDs that
// ResolveWeights re-checks).
type OverrideStore interface {
	LoadOverrides(ctx context.Context) ([]AxisOverride, error)
}

// MemoryOverrideStore is the in-memory/config override source: the
// preferred venue for overrides (no persistence needed, no migration
// chain — the Go-first chain binds only if this ticket stored shape,
// and it does not).
type MemoryOverrideStore struct {
	Overrides []AxisOverride
}

// LoadOverrides returns the configured fixture rows verbatim; tenant
// matching is enforced downstream by ResolveWeights so a mis-scoped
// fixture row fails closed instead of leaking across tenants.
func (m *MemoryOverrideStore) LoadOverrides(_ context.Context) ([]AxisOverride, error) {
	out := make([]AxisOverride, len(m.Overrides))
	copy(out, m.Overrides)
	return out, nil
}

// OverrideSelectSQL is the contracted override read: every override
// read carries its tenant_id predicate. There is exactly one query
// shape and it is predicated — an unpredicated variant is rejected by
// validateOverrideQuery (mutation-style, same posture as the 106d
// traversal predicate capture).
const OverrideSelectSQL = "SELECT tenant_id, axis, weight FROM rubric_weight_overrides WHERE tenant_id = $1"

// SQLOverrideStore loads overrides from a relational handle using the
// contracted predicated read. Query defaults to OverrideSelectSQL; it is
// a field (not a const inline) precisely so the predicate test can plant
// an unpredicated variant and prove it goes red.
type SQLOverrideStore struct {
	DB *sql.DB
	// Query overrides the contracted read (tests only — production uses
	// the default). Any text without a tenant_id predicate is rejected.
	Query string
}

func (s *SQLOverrideStore) queryText() string {
	if s.Query != "" {
		return s.Query
	}
	return OverrideSelectSQL
}

// validateOverrideQuery asserts the tenant-isolation shape of one
// override read: the statement must filter on tenant_id in its WHERE
// clause (a bare select-list mention is not a predicate). It is the
// shared assertion core for the predicate tests — substitute an
// unpredicated SELECT and resolution fails closed.
func validateOverrideQuery(query string) error {
	lower := strings.ToLower(query)
	where := strings.Index(lower, "where")
	if where < 0 || !strings.Contains(lower[where:], "tenant_id") {
		return errors.New("ranking: override read missing tenant_id predicate")
	}
	return nil
}

// LoadOverrides runs the contracted predicated read for the
// authenticated tenant. Rows scoped to any other tenant are skipped
// defensively (defense in depth behind the WHERE clause) and counted;
// the caller never sees them.
func (s *SQLOverrideStore) LoadOverrides(ctx context.Context) ([]AxisOverride, error) {
	tenantID, err := resolveTenantID(ctx)
	if err != nil {
		return nil, err
	}
	query := s.queryText()
	if err := validateOverrideQuery(query); err != nil {
		return nil, err
	}
	if s.DB == nil {
		return nil, errors.New("ranking: override store has no database handle")
	}
	rows, err := s.DB.QueryContext(ctx, query, tenantID)
	if err != nil {
		return nil, fmt.Errorf("ranking: load overrides: %w", err)
	}
	defer rows.Close()
	var out []AxisOverride
	for rows.Next() {
		var tenant, axis string
		var weight float64
		if err := rows.Scan(&tenant, &axis, &weight); err != nil {
			return nil, fmt.Errorf("ranking: scan override: %w", err)
		}
		if tenant != tenantID {
			continue // defense in depth: the WHERE clause scopes; this skips any bleed
		}
		out = append(out, AxisOverride{TenantID: tenant, Axis: Axis(axis), Weight: weight})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ranking: iterate overrides: %w", err)
	}
	return out, nil
}

// ErrNoTenantContext is returned when ctx carries no authenticated
// tenant context. Fail-closed: a missing context is an auth-plumbing
// bug, never a default-tenant fallback.
var ErrNoTenantContext = errors.New("ranking: no authenticated tenant context")

// ErrTenantOverrideRejected is returned when Options.TenantOverride
// names a tenant other than the authenticated one.
var ErrTenantOverrideRejected = errors.New("ranking: caller-supplied tenant override rejected")

// ErrForeignOverrideRejected is returned when an override row is scoped
// to a tenant other than the authenticated one. Cross-tenant overrides
// are prevented loudly — never applied, never silently dropped.
var ErrForeignOverrideRejected = errors.New("ranking: foreign tenant override rejected")

// resolveTenantID derives the ranking scope from the authenticated
// TenantContext ONLY. No caller argument participates.
func resolveTenantID(ctx context.Context) (string, error) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return "", ErrNoTenantContext
	}
	return tc.TenantID, nil
}

// checkTenantOverride enforces the TenantContext-only binding for the
// single caller-supplied tenant knob: empty (or equal) passes, anything
// else fails closed. Mirrors the 106d GraphNameOverride posture.
func checkTenantOverride(ctx context.Context, tenantOverride string) error {
	tenantID, err := resolveTenantID(ctx)
	if err != nil {
		return err
	}
	if tenantOverride != "" && tenantOverride != tenantID {
		return fmt.Errorf("%w: got %q", ErrTenantOverrideRejected, tenantOverride)
	}
	return nil
}

// ResolveWeights resolves the effective weight set for the authenticated
// tenant: base config plus tenant-scoped overrides, renormalized to sum
// 1. Every override row must be scoped to the context tenant or
// resolution fails closed with ErrForeignOverrideRejected.
func ResolveWeights(ctx context.Context, base WeightsConfig, store OverrideStore) (WeightsConfig, error) {
	tenantID, err := resolveTenantID(ctx)
	if err != nil {
		return WeightsConfig{}, err
	}
	if err := validateWeights(base); err != nil {
		return WeightsConfig{}, err
	}
	resolved := WeightsConfig{
		Version: base.Version,
		Weights: make(map[Axis]float64, len(base.Weights)),
	}
	for a, w := range base.Weights {
		resolved.Weights[a] = w
	}
	if store == nil {
		return resolved, nil
	}
	overrides, err := store.LoadOverrides(ctx)
	if err != nil {
		return WeightsConfig{}, err
	}
	applied := 0
	for _, o := range overrides {
		if o.TenantID != tenantID {
			return WeightsConfig{}, fmt.Errorf("%w: override for tenant %q under context %q (axis %q)",
				ErrForeignOverrideRejected, o.TenantID, tenantID, string(o.Axis))
		}
		if _, ok := resolved.Weights[o.Axis]; !ok {
			return WeightsConfig{}, fmt.Errorf("ranking: override names unknown axis %q", string(o.Axis))
		}
		if o.Weight < 0 || o.Weight > 1 || o.Weight != o.Weight {
			return WeightsConfig{}, fmt.Errorf("ranking: override weight out of range for axis %q: %v", string(o.Axis), o.Weight)
		}
		resolved.Weights[o.Axis] = o.Weight
		applied++
	}
	if applied == 0 {
		return resolved, nil
	}
	// Renormalize so the overridden set still sums to 1: overrides state
	// relative emphasis, and the engine scores on a closed budget.
	sum := 0.0
	for _, w := range resolved.Weights {
		sum += w
	}
	for a, w := range resolved.Weights {
		resolved.Weights[a] = w / sum
	}
	return resolved, nil
}
