package authz

// TKT-416e / ADR-017b D2/D4: the committed-state adapter for
// RefreshFamilyStore (R4/R5). The in-memory RefreshFamilyTracker in
// refresh_exchange.go stays the hermetic seam only; this adapter stores the
// opaque jti → family/sid bindings in tenant.auth_refresh_family and reads
// live sids from committed auth_sessions rows, so N × per-sid family
// revocation survives a Core restart.
//
// The rotation-state table holds NO subject, NO tenant id and NO device
// hint. The tenant schema is the isolation boundary; one adapter instance
// is bound to one resolved tenant scope, never to a caller string.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/uptrace/bun"
)

// RefreshBinding is one committed jti → family/sid binding. ExpiresAt is
// the validated credential's own expiry; no lifetime value is invented.
type RefreshBinding struct {
	JTI       string
	FamilyID  string
	SessionID string
	ExpiresAt time.Time
}

// RefreshFamilyBackend is the committed-state seam behind the adapter.
// Production opens schema-scoped Postgres handles; tests inject an
// in-memory backend so the suite needs no DSN and no venue. Every method
// takes the resolved tenant scope, never an unvalidated schema string.
type RefreshFamilyBackend interface {
	Put(ctx context.Context, scope string, binding RefreshBinding) error
	ByFamily(ctx context.Context, scope, familyID string) ([]RefreshBinding, error)
	ByJTI(ctx context.Context, scope, jti string) (RefreshBinding, error)
	LiveSIDs(ctx context.Context, scope, familyID string) ([]string, error)
}

// DurableRefreshFamily implements RefreshFamilyStore over committed rows.
// It caches nothing: a fresh instance after a restart reads the same
// bindings and the same live session rows the previous process committed.
type DurableRefreshFamily struct {
	scope   string
	backend RefreshFamilyBackend
	now     func() int64
	mu      sync.Mutex
	failed  bool
	lastErr error
}

// NewDurableRefreshFamily binds an adapter to a resolved tenant scope and a
// committed backend. A nil backend fail-closes: no family answer is given.
func NewDurableRefreshFamily(scope string, backend RefreshFamilyBackend) *DurableRefreshFamily {
	return &DurableRefreshFamily{scope: scope, backend: backend}
}

// SetClock installs a Unix-seconds clock for binding-expiry pruning. Tests
// inject a fixed clock; production uses the credential's own expiry.
func (d *DurableRefreshFamily) SetClock(now func() int64) { d.now = now }

// LastError reports the most recent commit failure. Record cannot return an
// error through the frozen RefreshFamilyStore interface, so a failed write
// marks the adapter and makes every subsequent family answer fail closed
// (Members returns nothing, FamilyOf returns empty) rather than serving a
// partially committed family.
func (d *DurableRefreshFamily) LastError() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lastErr
}

func (d *DurableRefreshFamily) fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failed = true
	d.lastErr = err
}

func (d *DurableRefreshFamily) isFailed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.failed
}

// Record upserts the opaque binding. Invalid identifiers are ignored, as
// in the in-memory tracker; a backend error marks the adapter failed so
// subsequent decisions deny instead of reading a partial family.
func (d *DurableRefreshFamily) Record(jti, familyID, sid string, expiryUnix int64) {
	if d == nil || d.backend == nil || jti == "" || familyID == "" || !validSessionSID(sid) || expiryUnix <= 0 {
		return
	}
	binding := RefreshBinding{
		JTI:       jti,
		FamilyID:  familyID,
		SessionID: sid,
		ExpiresAt: time.Unix(expiryUnix, 0).UTC(),
	}
	if err := d.backend.Put(context.Background(), d.scope, binding); err != nil {
		d.fail(err)
	}
}

// Members returns the live sids in a family — committed auth_sessions rows
// for that family plus the committed bindings — sorted for deterministic
// fan-out. Any read error or failed write yields no members rather than a
// partial revocation list.
func (d *DurableRefreshFamily) Members(familyID string) []string {
	if d == nil || d.backend == nil || familyID == "" || d.isFailed() {
		return nil
	}
	ctx := context.Background()
	bindings, err := d.backend.ByFamily(ctx, d.scope, familyID)
	if err != nil {
		d.fail(err)
		return nil
	}
	live, err := d.backend.LiveSIDs(ctx, d.scope, familyID)
	if err != nil {
		d.fail(err)
		return nil
	}

	now := int64(0)
	if d.now != nil {
		now = d.now()
	}
	out := make(map[string]struct{}, len(bindings)+len(live))
	for _, b := range bindings {
		if b.FamilyID != familyID || !validSessionSID(b.SessionID) {
			continue
		}
		if now > 0 && b.ExpiresAt.Unix() <= now {
			continue
		}
		out[b.SessionID] = struct{}{}
	}
	for _, sid := range live {
		if validSessionSID(sid) {
			out[sid] = struct{}{}
		}
	}
	sids := make([]string, 0, len(out))
	for sid := range out {
		sids = append(sids, sid)
	}
	sort.Strings(sids)
	return sids
}

// FamilyOf returns the family committed for a consumed jti, or empty for an
// unknown jti so the caller fails closed on reuse. A failed adapter never
// answers a family.
func (d *DurableRefreshFamily) FamilyOf(jti string) string {
	if d == nil || d.backend == nil || jti == "" || d.isFailed() {
		return ""
	}
	binding, err := d.backend.ByJTI(context.Background(), d.scope, jti)
	if err != nil {
		d.fail(err)
		return ""
	}
	return binding.FamilyID
}

var _ RefreshFamilyStore = (*DurableRefreshFamily)(nil)

// ---------------------------------------------------------------------------
// Production backend
// ---------------------------------------------------------------------------

// pgRefreshFamilyBackend stores rotation state in tenant_template-shaped
// tenant schemas. Like the TKT-416b bridge it opens a fresh schema-scoped
// Bun handle per operation and closes it on every path. No subject, tenant
// id, IP or user agent is ever read or written here.
type pgRefreshFamilyBackend struct {
	dsn        string
	openTenant func(string, string) (*bun.DB, error)
}

// NewPgRefreshFamilyBackend returns the production committed-state backend.
func NewPgRefreshFamilyBackend(dsn string) RefreshFamilyBackend {
	return &pgRefreshFamilyBackend{dsn: dsn, openTenant: models.NewSchemaScopedDB}
}

func (b *pgRefreshFamilyBackend) withDB(scope string, apply func(*bun.DB) error) error {
	if b == nil || !validAuthSessionSchema(scope) {
		return fmt.Errorf("%w: invalid tenant scope", ErrAuthSessionWriteDenied)
	}
	open := b.openTenant
	if open == nil {
		open = models.NewSchemaScopedDB
	}
	db, err := open(b.dsn, scope)
	if err != nil {
		return fmt.Errorf("%w: open tenant handle", ErrAuthSessionWriteDenied)
	}
	defer func() { _ = db.Close() }()
	return apply(db)
}

func (b *pgRefreshFamilyBackend) Put(ctx context.Context, scope string, binding RefreshBinding) error {
	if binding.JTI == "" || binding.FamilyID == "" || !validSessionSID(binding.SessionID) || binding.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: invalid binding", ErrAuthSessionWriteDenied)
	}
	model := &models.AuthRefreshFamily{
		JTI:       binding.JTI,
		FamilyID:  binding.FamilyID,
		SessionID: binding.SessionID,
		ExpiresAt: binding.ExpiresAt.UTC(),
	}
	return b.withDB(scope, func(db *bun.DB) error {
		_, err := db.NewInsert().Model(model).
			Column("jti", "family_id", "session_id", "expires_at").
			On("CONFLICT (jti) DO UPDATE SET " +
				"family_id = EXCLUDED.family_id, " +
				"session_id = EXCLUDED.session_id, " +
				"expires_at = EXCLUDED.expires_at").
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("%w: bind jti", ErrAuthSessionWriteDenied)
		}
		return nil
	})
}

func (b *pgRefreshFamilyBackend) ByFamily(ctx context.Context, scope, familyID string) ([]RefreshBinding, error) {
	if familyID == "" {
		return nil, fmt.Errorf("%w: empty family", ErrAuthSessionWriteDenied)
	}
	var rows []models.AuthRefreshFamily
	err := b.withDB(scope, func(db *bun.DB) error {
		return db.NewSelect().Model(&rows).
			Column("jti", "family_id", "session_id", "expires_at").
			Where("family_id = ?", familyID).Scan(ctx)
	})
	if err != nil {
		return nil, fmt.Errorf("%w: read family", ErrAuthSessionWriteDenied)
	}
	out := make([]RefreshBinding, 0, len(rows))
	for _, row := range rows {
		out = append(out, RefreshBinding{
			JTI:       row.JTI,
			FamilyID:  row.FamilyID,
			SessionID: row.SessionID,
			ExpiresAt: row.ExpiresAt,
		})
	}
	return out, nil
}

func (b *pgRefreshFamilyBackend) ByJTI(ctx context.Context, scope, jti string) (RefreshBinding, error) {
	if jti == "" {
		return RefreshBinding{}, fmt.Errorf("%w: empty jti", ErrAuthSessionWriteDenied)
	}
	var row models.AuthRefreshFamily
	err := b.withDB(scope, func(db *bun.DB) error {
		return db.NewSelect().Model(&row).
			Column("jti", "family_id", "session_id", "expires_at").
			Where("jti = ?", jti).Scan(ctx)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshBinding{}, nil
	}
	if err != nil {
		return RefreshBinding{}, fmt.Errorf("%w: read jti", ErrAuthSessionWriteDenied)
	}
	return RefreshBinding{
		JTI:       row.JTI,
		FamilyID:  row.FamilyID,
		SessionID: row.SessionID,
		ExpiresAt: row.ExpiresAt,
	}, nil
}

func (b *pgRefreshFamilyBackend) LiveSIDs(ctx context.Context, scope, familyID string) ([]string, error) {
	if familyID == "" {
		return nil, fmt.Errorf("%w: empty family", ErrAuthSessionWriteDenied)
	}
	var rows []models.AuthSession
	err := b.withDB(scope, func(db *bun.DB) error {
		return db.NewSelect().Model(&rows).Column("session_id").
			Where("refresh_family_id = ?", familyID).
			Where("revoked_at IS NULL").Scan(ctx)
	})
	if err != nil {
		return nil, fmt.Errorf("%w: read live session rows", ErrAuthSessionWriteDenied)
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.SessionID)
	}
	return out, nil
}

var _ RefreshFamilyBackend = (*pgRefreshFamilyBackend)(nil)

// ---------------------------------------------------------------------------
// In-memory committed-state fake (hermetic mode)
// ---------------------------------------------------------------------------

// memoryRefreshFamilyBackend is the fake committed state. It lives only in
// the test process, but the adapter reads ONLY through this seam — discarding
// an adapter instance and rebuilding one over the same backend is the
// restart proof in TestFamilyRevokeSurvivesRestart.
type memoryRefreshFamilyBackend struct {
	mu       sync.Mutex
	bindings map[string]RefreshBinding
	sessions map[string]string // sid -> familyID, mirroring live auth_sessions rows
	fail     error
}

func newMemoryRefreshFamilyBackend() *memoryRefreshFamilyBackend {
	return &memoryRefreshFamilyBackend{
		bindings: make(map[string]RefreshBinding),
		sessions: make(map[string]string),
	}
}

func (m *memoryRefreshFamilyBackend) setFail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

// seedSession mirrors a committed auth_sessions row with revoked_at NULL.
func (m *memoryRefreshFamilyBackend) seedSession(familyID, sid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[sid] = familyID
}

func (m *memoryRefreshFamilyBackend) Put(_ context.Context, _ string, binding RefreshBinding) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.bindings[binding.JTI] = binding
	return nil
}

func (m *memoryRefreshFamilyBackend) ByFamily(_ context.Context, _, familyID string) ([]RefreshBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	out := make([]RefreshBinding, 0)
	for _, b := range m.bindings {
		if b.FamilyID == familyID {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryRefreshFamilyBackend) ByJTI(_ context.Context, _, jti string) (RefreshBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return RefreshBinding{}, m.fail
	}
	return m.bindings[jti], nil
}

func (m *memoryRefreshFamilyBackend) LiveSIDs(_ context.Context, _, familyID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	out := make([]string, 0)
	for sid, family := range m.sessions {
		if family == familyID {
			out = append(out, sid)
		}
	}
	return out, nil
}

var _ RefreshFamilyBackend = (*memoryRefreshFamilyBackend)(nil)
