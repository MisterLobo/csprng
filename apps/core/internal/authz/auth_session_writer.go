package authz

// TKT-416e / ADR-017b D4-D5: the narrow Core-only writer for durable
// tenant.auth_sessions rows (R1-R3). It is called ONLY from the validated
// refresh branch, after a remembered session's mint/rotation succeeds, with
// fields taken from the validated credential. There is no RPC here, no
// Valkey key and no client-supplied lifetime.
//
// Two running modes, both exercised by hermetic tests: the production mode
// opens a schema-scoped Bun handle, issues SET LOCAL search_path first,
// verifies current_schema() against the F3 id-keyed tenant channel and only
// then upserts; the dev/test mode injects an in-memory writer that refuses
// to boot in production. Every failure (nil writer, parse or resolve
// failure, schema mismatch, store error) is error-deny at the caller.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ErrAuthSessionWriteDenied is the generic refusal for every failure on
// this path. It wraps the refresh denial so a caller needs one errors.Is
// check and learns nothing about which control denied.
var ErrAuthSessionWriteDenied = fmt.Errorf("%w: auth session write refused", ErrRefreshExchangeDenied)

// AuthSessionScope is the server-side tenant scope of one write. The only
// caller-supplied part is the validated tenant id carried by the credential;
// the channel and its schema are resolved from the directory on the server,
// never from a request string.
type AuthSessionScope struct {
	TenantID string
}

// AuthSessionRow is the durable row shape. SessionID, Sub, RefreshFamilyID
// and ExpiresAt are provenance-bound to the validated credential. UserAgent
// and LastIP are nullable informational hints copied into columns only:
// no authorization predicate, denylist key, subject resolution or family
// decision reads them (ADR-017b D5/D6).
type AuthSessionRow struct {
	SessionID       string
	Sub             string
	RefreshFamilyID string
	ExpiresAt       time.Time
	UserAgent       *string
	LastIP          *string
}

// AuthSessionWriter is the narrow capability the validated refresh branch
// holds. A proxy never receives it.
type AuthSessionWriter interface {
	Upsert(ctx context.Context, scope AuthSessionScope, row AuthSessionRow) error
}

// authSessionTenantTx is the fail-closed statement-order seam. SetSearchPath
// must be the first statement, CurrentSchema must confirm the resolved
// channel, and only then may Upsert write. Both modes implement it; tests
// inject a recorder so the order is asserted without a venue.
type authSessionTenantTx interface {
	SetSearchPath(ctx context.Context, schema string) error
	CurrentSchema(ctx context.Context) (string, error)
	Upsert(ctx context.Context, row AuthSessionRow) error
	Commit() error
	Close() error
}

// pgAuthSessionTenantTx owns exactly one tenant handle and one transaction.
// The handle is always closed, on commit and on every refusal path.
type pgAuthSessionTenantTx struct {
	db *bun.DB
	tx bun.Tx
}

func (t *pgAuthSessionTenantTx) hasTx() bool { return t != nil && t.tx.Tx != nil }

func newPgAuthSessionTenantTx(ctx context.Context, dsn, schema string, open func(string, string) (*bun.DB, error)) (authSessionTenantTx, error) {
	if !validAuthSessionSchema(schema) {
		return nil, fmt.Errorf("%w: invalid resolved schema", ErrAuthSessionWriteDenied)
	}
	if open == nil {
		open = models.NewSchemaScopedDB
	}
	db, err := open(dsn, schema)
	if err != nil {
		return nil, fmt.Errorf("%w: open tenant handle", ErrAuthSessionWriteDenied)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: begin tenant transaction", ErrAuthSessionWriteDenied)
	}
	t := &pgAuthSessionTenantTx{db: db, tx: tx}
	// FIRST statement in the transaction, before any tenant query.
	if err := t.SetSearchPath(ctx, schema); err != nil {
		_ = t.Close()
		return nil, err
	}
	return t, nil
}

func (t *pgAuthSessionTenantTx) SetSearchPath(ctx context.Context, schema string) error {
	if !t.hasTx() || !validAuthSessionSchema(schema) {
		return fmt.Errorf("%w: set search_path", ErrAuthSessionWriteDenied)
	}
	if _, err := t.tx.ExecContext(ctx, "SET LOCAL search_path TO "+quoteAuthSessionIdent(schema)); err != nil {
		return fmt.Errorf("%w: set search_path", ErrAuthSessionWriteDenied)
	}
	return nil
}

func (t *pgAuthSessionTenantTx) CurrentSchema(ctx context.Context) (string, error) {
	if !t.hasTx() {
		return "", fmt.Errorf("%w: current_schema", ErrAuthSessionWriteDenied)
	}
	var got string
	if err := t.tx.NewRaw(`SELECT current_schema()`).Scan(ctx, &got); err != nil {
		return "", fmt.Errorf("%w: current_schema", ErrAuthSessionWriteDenied)
	}
	return got, nil
}

func (t *pgAuthSessionTenantTx) Upsert(ctx context.Context, row AuthSessionRow) error {
	if !t.hasTx() || !validAuthSessionRow(row) {
		return fmt.Errorf("%w: upsert", ErrAuthSessionWriteDenied)
	}
	model := &models.AuthSession{
		SessionID:       row.SessionID,
		Sub:             row.Sub,
		RefreshFamilyID: row.RefreshFamilyID,
		ExpiresAt:       row.ExpiresAt.UTC(),
		UserAgent:       row.UserAgent,
		LastIP:          row.LastIP,
	}
	_, err := t.tx.NewInsert().Model(model).
		Column("session_id", "sub", "refresh_family_id", "expires_at", "user_agent", "last_ip").
		On("CONFLICT (session_id, sub) DO UPDATE SET " +
			"refresh_family_id = EXCLUDED.refresh_family_id, " +
			"expires_at = EXCLUDED.expires_at, " +
			"last_seen_at = now(), " +
			"user_agent = EXCLUDED.user_agent, " +
			"last_ip = EXCLUDED.last_ip").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("%w: upsert", ErrAuthSessionWriteDenied)
	}
	return nil
}

func (t *pgAuthSessionTenantTx) Commit() error {
	if !t.hasTx() {
		return fmt.Errorf("%w: commit", ErrAuthSessionWriteDenied)
	}
	committed := t.tx
	t.tx = bun.Tx{}
	if err := committed.Commit(); err != nil {
		_ = t.Close()
		return fmt.Errorf("%w: commit", ErrAuthSessionWriteDenied)
	}
	if t.db != nil {
		_ = t.db.Close()
		t.db = nil
	}
	return nil
}

func (t *pgAuthSessionTenantTx) Close() error {
	if t == nil {
		return nil
	}
	var err error
	if t.hasTx() {
		err = t.tx.Rollback()
		t.tx = bun.Tx{}
	}
	if t.db != nil {
		_ = t.db.Close()
		t.db = nil
	}
	return err
}

// pgAuthSessionWriter is the production writer. It resolves the tenant
// channel through the SAME F3 id-keyed door SubjectFor uses, then writes
// only into that channel's verified schema. Every error denies.
type pgAuthSessionWriter struct {
	dsn        string
	tenants    TenantDirectory
	openTenant func(string, string) (*bun.DB, error)
	begin      func(context.Context, string, string, func(string, string) (*bun.DB, error)) (authSessionTenantTx, error)
}

// NewPgAuthSessionWriter returns the production writer over the loaded DSN
// and tenant directory. Both carriers are required: a nil directory or an
// empty DSN denies rather than writing into an unverified schema.
func NewPgAuthSessionWriter(dsn string, tenants TenantDirectory) AuthSessionWriter {
	return &pgAuthSessionWriter{dsn: dsn, tenants: tenants}
}

func (w *pgAuthSessionWriter) Upsert(ctx context.Context, scope AuthSessionScope, row AuthSessionRow) error {
	// A typed-nil production writer in the config interface denies here;
	// there is no silent no-op write on the production seam.
	if w == nil || w.tenants == nil || strings.TrimSpace(w.dsn) == "" || !validAuthSessionRow(row) {
		return fmt.Errorf("%w: unconfigured writer", ErrAuthSessionWriteDenied)
	}
	id, err := uuid.Parse(strings.TrimSpace(scope.TenantID))
	if err != nil || id == uuid.Nil {
		return fmt.Errorf("%w: invalid validated tenant id", ErrAuthSessionWriteDenied)
	}
	ch, err := ResolveTenantChannelByID(ctx, w.tenants, id)
	if err != nil || ch.IsZero() {
		return fmt.Errorf("%w: tenant channel unresolved", ErrAuthSessionWriteDenied)
	}

	begin := w.begin
	if begin == nil {
		begin = newPgAuthSessionTenantTx
	}
	tx, err := begin(ctx, w.dsn, ch.Schema, w.openTenant)
	if err != nil {
		return fmt.Errorf("%w: open tenant transaction", ErrAuthSessionWriteDenied)
	}
	defer func() { _ = tx.Close() }()

	got, err := tx.CurrentSchema(ctx)
	if err != nil || got != ch.Schema {
		return fmt.Errorf("%w: current_schema mismatch", ErrAuthSessionWriteDenied)
	}
	if err := tx.Upsert(ctx, row); err != nil {
		return fmt.Errorf("%w: durable row write", ErrAuthSessionWriteDenied)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit", ErrAuthSessionWriteDenied)
	}
	return nil
}

var _ AuthSessionWriter = (*pgAuthSessionWriter)(nil)

// memoryAuthSessionWriter is the hermetic mode. One row per (sub,
// session_id) key, counted writes for the duplicate-upsert pin, and no
// network, DSN or venue. It refuses production explicitly: an in-memory
// session row store silently serving prod traffic is a lost-session
// incident, not a convenience.
type memoryAuthSessionWriter struct {
	mu     sync.Mutex
	rows   map[string]AuthSessionRow
	writes int
	fail   error
}

func newMemoryAuthSessionWriter() *memoryAuthSessionWriter {
	return &memoryAuthSessionWriter{rows: make(map[string]AuthSessionRow)}
}

// NewMemoryAuthSessionWriter is the explicit dev/test opt-in.
func NewMemoryAuthSessionWriter(environment string) (AuthSessionWriter, error) {
	if authSessionProductionEnvironment(environment) {
		return nil, ErrAuthSessionWriteDenied
	}
	return newMemoryAuthSessionWriter(), nil
}

func authSessionProductionEnvironment(environment string) bool {
	switch strings.ToLower(strings.TrimSpace(environment)) {
	case "prod", "production", "staging":
		return true
	default:
		return false
	}
}

func (w *memoryAuthSessionWriter) setFail(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fail = err
}

func (w *memoryAuthSessionWriter) Upsert(_ context.Context, _ AuthSessionScope, row AuthSessionRow) error {
	if w == nil || !validAuthSessionRow(row) {
		return ErrAuthSessionWriteDenied
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fail != nil {
		return fmt.Errorf("%w: store error", ErrAuthSessionWriteDenied)
	}
	if w.rows == nil {
		w.rows = make(map[string]AuthSessionRow)
	}
	w.rows[row.Sub+"|"+row.SessionID] = row
	w.writes++
	return nil
}

var _ AuthSessionWriter = (*memoryAuthSessionWriter)(nil)

// validAuthSessionRow pins the provenance fields before a byte is written.
// The hint pointers are deliberately NOT inspected here: they are copied
// into columns, never read as an authorization input.
func validAuthSessionRow(row AuthSessionRow) bool {
	return validSessionSID(row.SessionID) &&
		strings.TrimSpace(row.Sub) != "" &&
		strings.TrimSpace(row.RefreshFamilyID) != "" &&
		!row.ExpiresAt.IsZero()
}

// validAuthSessionSchema and quoteAuthSessionIdent are defense in depth on
// top of the F3 resolver: a resolved schema is a code-defined identifier,
// never request input, but it still must be safe to interpolate into DDL.
func validAuthSessionSchema(schema string) bool {
	if schema == "" || len(schema) > 64 {
		return false
	}
	for _, r := range schema {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

func quoteAuthSessionIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
