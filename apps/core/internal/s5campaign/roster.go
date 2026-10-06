package s5campaign

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// RosterMember is one row of one tenancy's roster, read under that
// tenancy's scope. It carries the tenancy's OWN reference for the
// person and nothing about any other tenancy — which is the property,
// not an accident of the shape.
type RosterMember struct {
	AnchorID uuid.UUID `bun:"user_id"`
	Role     string    `bun:"role"`
}

// Provider reports whether this tenancy's roster names this member as
// provider-kind.
func (m RosterMember) Provider() bool { return ProviderRole(m.Role) }

// ScopedRosterReader reads the C-side grant table under one tenancy's
// SET LOCAL scope.
//
// The scope is not decoration. public.memberships carries strict
// isolation with NO operator bypass (000011), so a scopeless read sees
// nothing at all — which means an unscoped implementation could not
// return a roster, and a scoped one cannot return another tenancy's.
// The campaign therefore has no possible shape in which this read
// assembles a human-to-tenancies map: it is physically one tenancy per
// call, and the returned slice is discarded at that tenancy's terminal
// event.
type ScopedRosterReader struct {
	Platform *bun.DB
}

// NewScopedRosterReader returns a reader on the platform handle. A nil
// handle panics at wiring, mirroring the production directories, so a
// misconfigured campaign cannot silently read nothing.
func NewScopedRosterReader(db *bun.DB) *ScopedRosterReader {
	if db == nil {
		panic("s5campaign: NewScopedRosterReader requires a non-nil *bun.DB")
	}
	return &ScopedRosterReader{Platform: db}
}

var _ RosterReader = (*ScopedRosterReader)(nil)

// Read implements RosterReader.
func (s *ScopedRosterReader) Read(ctx context.Context, tenantID uuid.UUID, _ string) ([]RosterMember, error) {
	if tenantID == uuid.Nil {
		return nil, fmt.Errorf("s5campaign: roster read for a nil tenancy")
	}
	tx, err := s.Platform.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("s5campaign: begin scoped roster read: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	var rows []RosterMember
	if err := tx.NewRaw(rosterSQL).Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("s5campaign: read scoped roster: %v", err)
	}
	return rows, nil
}

// ScopedCensusReader runs the closing census: the cross-tenant
// measurement sampled under EACH named scope and joined in Go, plus the
// three probes that belong to the record's own tenancy.
//
// Why the sampling is per scope and the arithmetic is here. 000011 gives
// public.memberships strict isolation and NO operator bypass, so a read
// inside one tenancy's scope can only ever see that tenancy's rows. The
// quoted global probe (`... group by user_id having count(distinct
// tenant_id) > 1`) therefore returns zero rows at every instant — it was
// measured at zero with a known multi-tenant anchor seeded, in every
// lawful session state — and asserting it zero enforced a vacuity as an
// invariant. The only non-vacuous form on this venue is per-anchor
// samples taken under each tenancy's own SET LOCAL and joined outside
// SQL, which is what this reader does.
//
// What it refuses, and why each refusal is a property rather than
// defensiveness:
//
//   - A request naming no anchor or no scope measures nothing, so it is
//     refused instead of reported as a census of zero.
//   - A sample taken under the wrong scope is refused (the M7 kill): the
//     pin is READ BACK, not trusted.
//   - A sampled tenant_id that is not the scope it was read under is
//     refused. Isolation guarantees it, so this is the assertion that
//     turns "isolation pins the read" into "the sample provably belongs to
//     the scope it was taken in" — and it is what would fire if the RLS
//     policy on this table ever gained a bypass.
type ScopedCensusReader struct {
	Platform *bun.DB
}

// NewScopedCensusReader returns a census reader on the platform handle.
func NewScopedCensusReader(db *bun.DB) *ScopedCensusReader {
	if db == nil {
		panic("s5campaign: NewScopedCensusReader requires a non-nil *bun.DB")
	}
	return &ScopedCensusReader{Platform: db}
}

var _ CensusReader = (*ScopedCensusReader)(nil)

// anchorTenantRow is one (anchor, tenancy) grant pair observed inside a
// single scope.
type anchorTenantRow struct {
	UserID   uuid.UUID `bun:"user_id"`
	TenantID uuid.UUID `bun:"tenant_id"`
}

// Census implements CensusReader.
func (s *ScopedCensusReader) Census(ctx context.Context, req CensusRequest) (ClosingCensus, error) {
	if req.TenantID == uuid.Nil {
		return ClosingCensus{}, fmt.Errorf("s5campaign: census for a nil tenancy")
	}
	if len(req.Anchors) == 0 {
		return ClosingCensus{}, fmt.Errorf("s5campaign: census for tenancy %s names no anchor — refusing to report a census that measured no population", req.TenantID)
	}
	if len(req.Scopes) == 0 {
		return ClosingCensus{}, fmt.Errorf("s5campaign: census for tenancy %s names no scope — a cross-tenant reading needs at least one scope to sample", req.TenantID)
	}

	// The cross-tenant measurement. Each anchor's spread counts how many
	// DISTINCT tenancies hold a grant for it, sampled one scope at a time
	// and joined here in Go. It saturates at CensusDepthLimit: past
	// "more than one" the property is already violated and the exact
	// width would be carrying a tenancy count for nothing.
	spread := make(map[uuid.UUID]int, len(req.Anchors))
	for _, a := range req.Anchors {
		spread[a] = 0
	}
	for _, scope := range req.Scopes {
		seenHere, err := s.scopeAnchorTenants(ctx, scope, req.Anchors)
		if err != nil {
			return ClosingCensus{}, err
		}
		for a := range seenHere {
			if spread[a] < CensusDepthLimit {
				spread[a]++
			}
		}
	}
	multi := MultiTenantCensus{Measured: true, AnchorsSampled: len(req.Anchors)}
	for _, a := range req.Anchors {
		n := spread[a]
		if n > 1 {
			multi.AnchorsMultiTenancy++
		}
		// The widest spread ANY sampled anchor showed, not only a
		// violating one: AC-6 reports per population, and "deferred
		// anchor: exactly 1" is the reading of a clean anchor. A max
		// taken over violators only would report 0 for every green
		// campaign and could not tell a held-single grant from a blind
		// sample.
		if n > multi.MaxAnchorTenancies {
			multi.MaxAnchorTenancies = n
		}
	}

	// The record's own three probes, under the record's own scope. These
	// are row counts rather than tenancy spreads, so a per-scope reading
	// is their honest scope and they are deliberately NOT unioned.
	out, err := s.scopedProbes(ctx, req.TenantID)
	if err != nil {
		return ClosingCensus{}, err
	}
	out.MultiTenantUserIDs = multi
	return out, nil
}

// scopeAnchorTenants samples the named anchors under ONE scope and
// returns the set of them that hold a grant there.
//
// The returned SET is per-scope on purpose: the union across scopes is
// counted by the caller and never materialized as a tenant list, so the
// reader's whole working state is "this anchor, or not" per scope.
func (s *ScopedCensusReader) scopeAnchorTenants(ctx context.Context, scope uuid.UUID, anchors []uuid.UUID) (map[uuid.UUID]bool, error) {
	tx, err := s.Platform.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("s5campaign: begin scoped census sample: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, scope); err != nil {
		return nil, err
	}
	// Assert the pin took, rather than trusting it. A mutation that drops
	// the setScope call above leaves every sample reading whatever the
	// HANDLE's default scope is (here the nil-tenant GUC), and a census
	// taken outside the scope it claims is worse than no census at all.
	// This check is what makes the pin observable: the opaque_records
	// probes carry the operator bypass (000011), so on the campaign's
	// operator handle a scope change is invisible to them.
	pinned, err := currentScope(ctx, tx)
	if err != nil {
		return nil, err
	}
	if pinned != scope {
		return nil, fmt.Errorf("s5campaign: census sample ran under scope %s, want %s — refusing to union a sample taken outside the tenancy it was taken in", pinned, scope)
	}
	var rows []anchorTenantRow
	if err := tx.NewRaw(censusAnchorTenantsSQL+censusAnchorList(anchors)).Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("s5campaign: census sample over %d anchor(s) in scope %s: %v", len(anchors), scope, err)
	}
	seen := map[uuid.UUID]bool{}
	for _, r := range rows {
		// Isolation guarantees every sampled row carries the scope's own
		// tenant_id. Asserting it is what makes the sample provably
		// scoped: if the policy on public.memberships ever gained a
		// bypass, this refuses instead of silently unioning a foreign
		// tenancy into a tenancy's census.
		if r.TenantID != scope {
			return nil, fmt.Errorf("s5campaign: census sample under scope %s returned tenant_id %s for anchor %s — refusing to union a foreign tenancy into this scope", scope, r.TenantID, r.UserID)
		}
		seen[r.UserID] = true
	}
	return seen, nil
}

// scopedProbes runs the record's own three census probes under the
// record's own scope, with the pin read back.
func (s *ScopedCensusReader) scopedProbes(ctx context.Context, tenantID uuid.UUID) (ClosingCensus, error) {
	tx, err := s.Platform.BeginTx(ctx, nil)
	if err != nil {
		return ClosingCensus{}, fmt.Errorf("s5campaign: begin scoped census: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, tenantID); err != nil {
		return ClosingCensus{}, err
	}
	pinned, err := currentScope(ctx, tx)
	if err != nil {
		return ClosingCensus{}, err
	}
	if pinned != tenantID {
		return ClosingCensus{}, fmt.Errorf("s5campaign: census for tenancy %s ran under scope %s — refusing to report a census taken outside the tenancy it belongs to", tenantID, pinned)
	}
	var out ClosingCensus
	for _, probe := range []struct {
		sql string
		dst *int
	}{
		{censusSharedSubsSQL, &out.SharedSubs},
		{censusVaultV1SQL, &out.VaultV1Rows},
		{censusTenantBoundUserIDsSQL, &out.TenantBoundUserIDs},
	} {
		if err := tx.QueryRowContext(ctx, probe.sql, tenantID).Scan(probe.dst); err != nil {
			return ClosingCensus{}, fmt.Errorf("s5campaign: census probe %q: %v", probe.sql, err)
		}
	}
	return out, nil
}

// currentScope reads back the transaction's pinned tenant scope. It is
// how the census reader proves its own SET LOCAL took effect rather than
// assuming it.
func currentScope(ctx context.Context, tx bun.Tx) (uuid.UUID, error) {
	var raw string
	if err := tx.QueryRowContext(ctx, currentScopeSQL).Scan(&raw); err != nil {
		return uuid.Nil, fmt.Errorf("s5campaign: read pinned tenant scope: %v", err)
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, fmt.Errorf("s5campaign: pinned tenant scope %q is not a uuid: %v", raw, err)
	}
	return id, nil
}

// setScope pins the transaction's tenant scope. It MUST run inside a
// transaction: SET LOCAL has no effect outside one, so a scopeless call
// would silently widen back to the handle default. The id is a typed
// UUID rendered by String — never raw input — so interpolation is safe.
func setScope(ctx context.Context, tx bun.Tx, id uuid.UUID) error {
	if _, err := tx.NewRaw(setScopeSQL + id.String() + "'").Exec(ctx); err != nil {
		return fmt.Errorf("s5campaign: set tenant scope: %v", err)
	}
	return nil
}
