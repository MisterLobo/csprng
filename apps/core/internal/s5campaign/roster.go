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

// ScopedCensusReader runs the four closing-census probes, each inside
// one tenancy's scope.
//
// The scoping is load-bearing twice over. It is required, because 000011
// gives public.memberships no operator bypass and an unscoped count
// reads zero whether or not rows survive — the vacuous-census shape
// TKT-218b recorded as F4. And it is what makes a cross-scope total
// unrepresentable here: the reader returns four ints for ONE tenancy and
// has no way to express a sum across them.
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

// Census implements CensusReader.
func (s *ScopedCensusReader) Census(ctx context.Context, tenantID uuid.UUID, _ string) (ClosingCensus, error) {
	if tenantID == uuid.Nil {
		return ClosingCensus{}, fmt.Errorf("s5campaign: census for a nil tenancy")
	}
	tx, err := s.Platform.BeginTx(ctx, nil)
	if err != nil {
		return ClosingCensus{}, fmt.Errorf("s5campaign: begin scoped census: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, tenantID); err != nil {
		return ClosingCensus{}, err
	}
	// Assert the pin took, rather than trusting it. This is not
	// ceremony: a mutation that dropped the setScope call above leaves
	// every probe reading whatever the HANDLE's default scope is, and on
	// this venue that default is the nil-tenant GUC — so the membership
	// probe would still read zero and the census would still be
	// structurally zero. That is precisely TKT-218b's F4/F5 shape, and
	// it is why the reader now refuses instead of reporting a number it
	// cannot vouch for.
	//
	// The check is what makes the scope pin observable at all: the
	// opaque_records probes carry the operator bypass (000011), so on the
	// campaign's operator handle a scope change is invisible to them, and
	// the memberships probe is structurally zero under ANY scope. Reading
	// back the GUC is the only place the pin is actually testable.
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
		{censusMultiTenantSQL, &out.MultiTenantUserIDs},
		{censusSharedSubsSQL, &out.SharedSubs},
		{censusVaultV1SQL, &out.VaultV1Rows},
		{censusTenantBoundUserIDsSQL, &out.TenantBoundUserIDs},
	} {
		if err := tx.QueryRowContext(ctx, probe.sql).Scan(probe.dst); err != nil {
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
