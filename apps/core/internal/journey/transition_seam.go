// TKT-368g / ADR-049 D4(vi), D5, D7 — the combined TransitionAndAudit seam.
//
// ONE transaction handle carries BOTH the fail-closed CAS predecessor predicate
// and the single mask-only D9 receipt row. Zero CAS rows ⇒ the status cell is
// untouched and exactly one refusal receipt is written; there is no last-write-
// wins path and no second BeginTx on the success path. The seam owns no SDK and
// no direct DB call — the store is an injected port, so tests run on a fake and
// production supplies a Bun adapter over the same interface.
package journey

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// D9AuditRow is the closed mask-only receipt tuple. There is no free-form
// metadata field and no PII/card/identity cell — by construction, not policy.
type D9AuditRow struct {
	TenantID string
	Class    string
	Effect   string
	Verdict  string
}

// TransitionSpec is one guarded edge decision. Fact is tri-state; the zero
// value (FactUndecidable) refuses, so an uninitialized spec fails closed.
type TransitionSpec struct {
	TenantID string
	// Slug is the non-PII routing label (ADR-049 D3) carried only so the
	// after-commit JourneyStepCompleted event can mint its conformance row.
	Slug  string
	From  TenantStatus
	To    TenantStatus
	Class string
	Fact  Fact
}

// Terminal classes returned by the workflow. The workflow's terminal class is
// carried in an opaque result envelope, never as a second return value that a
// caller could mistake for an error (ADR-049 D3).
const (
	TerminalPending      = "pending"
	TerminalTransitioned = "transitioned"
	TerminalRefused      = "refused"
)

// Refusal codes. SeamRefusalGated is the frozen 409 wire code.
const (
	SeamRefusalGated       = CodeInvalidTransition  // gated/unlisted edge
	SeamRefusalUndecidable = CodeUndecidable        // evidence not decided
	SeamRefusalAuditFailed = CodeAuditFailed        // receipt could not commit
	SeamRefusalCASMiss     = "predecessor_mismatch" // lost the CAS race
)

// TransitionVerdict is the outcome of one seam application. StatusWritten is
// true only on the CAS-success path; Refusal is true on every zero-write path.
type TransitionVerdict struct {
	Terminal      string
	Code          string
	From          TenantStatus
	To            TenantStatus
	CommittedAt   time.Time
	StatusWritten bool
	Refusal       bool
}

// TransitionTx is one storage transaction handle. All calls occur on the SAME
// handle; Commit(ctx) publishes the staged status change and the receipt
// together. ctx is carried end-to-end (signer and SQL both use the caller's
// deadline) — no context.Background() on a request-path handle.
type TransitionTx interface {
	CASStatus(ctx context.Context, tenantID string, from, to TenantStatus) (int64, error)
	AppendAudit(ctx context.Context, row D9AuditRow) error
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// TransitionStore opens one transaction handle per transition.
type TransitionStore interface {
	Begin(ctx context.Context) (TransitionTx, error)
}

// errEngineDown is the sentinel a carrier returns when the workflow engine is
// unreachable. The request path maps it to a visible refusal + the ADR-041 D6
// recovery affordance, never to a partial advance.
var errEngineDown = errors.New("journey: transition engine down")

// ErrEngineDown is the exported form consumed at the request boundary.
var ErrEngineDown = errEngineDown

// productionEnvironment reports whether the process is in a production
// posture (CSPRNG_ENV/ENV win; APP_ENV=prod is the established core
// convention). A no-infra adapter must refuse to boot there.
func productionEnvironment() bool {
	for _, key := range []string{"CSPRNG_ENV", "ENV"} {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(key))); v == "prod" || v == "production" {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "prod")
}

// CombinedSeam applies one guarded transition atomically.
type CombinedSeam struct {
	Store  TransitionStore
	Alerts AlertSink
	Clock  func() time.Time
}

func (s *CombinedSeam) now() time.Time {
	if s != nil && s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

func (s *CombinedSeam) alert(ctx context.Context, class string) {
	if s != nil && s.Alerts != nil {
		s.Alerts.Alert(ctx, class)
	}
}

// Apply commits one edge through the combined seam. Guard ordering is
// fail-closed: closed-set membership → decided fact → CAS → same-tx status +
// receipt write → commit. Every refusal writes exactly one refusal receipt and
// no status cell.
func (s *CombinedSeam) Apply(ctx context.Context, spec TransitionSpec) (TransitionVerdict, error) {
	v := TransitionVerdict{Terminal: TerminalRefused, From: spec.From, To: spec.To, CommittedAt: s.now()}
	if s == nil || s.Store == nil {
		v.Refusal = true
		v.Code = SeamRefusalAuditFailed
		return v, fmt.Errorf("journey: combined seam: nil store")
	}
	// Normalize an unregistered class to the registered refusal class so no
	// unregistered string ever lands as a D9 receipt class (AC9c).
	class := spec.Class
	if !IsRegisteredTransitionClass(class) {
		class = ClassConfirmSeamFailure
	}

	refuse := func(code string, cause error) (TransitionVerdict, error) {
		s.alert(ctx, class)
		v.Refusal = true
		v.Code = code
		row := D9AuditRow{TenantID: spec.TenantID, Class: class, Effect: string(spec.From), Verdict: VerdictRefused}
		if err := s.writeReceipt(ctx, row); err != nil {
			return v, fmt.Errorf("journey: refusal receipt: %w (cause: %v)", err, cause)
		}
		if cause != nil {
			return v, cause
		}
		return v, nil
	}

	// 1. Closed-set membership with a landed handler. Gated and unlisted
	// edges both refuse at the guard with zero writes.
	if !D2HandlerRegistered(spec.From, spec.To) {
		return refuse(SeamRefusalGated, nil)
	}
	// 2. A tri-state fact must be decided; anything else fails closed.
	if spec.Fact != FactDecided {
		return refuse(SeamRefusalUndecidable, nil)
	}

	// 3. One tx: CAS predecessor → same-tx status + receipt → commit.
	tx, err := s.Store.Begin(ctx)
	if err != nil {
		return refuse(SeamRefusalAuditFailed, fmt.Errorf("journey: seam begin: %w", err))
	}
	affected, err := tx.CASStatus(ctx, spec.TenantID, spec.From, spec.To)
	if err != nil {
		_ = tx.Rollback(ctx)
		return refuse(SeamRefusalAuditFailed, fmt.Errorf("journey: CAS: %w", err))
	}
	if affected == 0 {
		_ = tx.Rollback(ctx)
		return refuse(SeamRefusalCASMiss, nil)
	}
	row := D9AuditRow{TenantID: spec.TenantID, Class: class, Effect: string(spec.To), Verdict: VerdictTransitioned}
	if err := tx.AppendAudit(ctx, row); err != nil {
		_ = tx.Rollback(ctx)
		return refuse(SeamRefusalAuditFailed, fmt.Errorf("journey: audit append: %w", err))
	}
	if err := tx.Commit(ctx); err != nil {
		return refuse(SeamRefusalAuditFailed, fmt.Errorf("journey: seam commit: %w", err))
	}
	return TransitionVerdict{
		Terminal:      TerminalTransitioned,
		From:          spec.From,
		To:            spec.To,
		CommittedAt:   s.now(),
		StatusWritten: true,
	}, nil
}

// writeReceipt writes one mask-only refusal receipt on its own handle (a
// refusal never writes a status cell, so a single-row tx is sufficient).
func (s *CombinedSeam) writeReceipt(ctx context.Context, row D9AuditRow) error {
	tx, err := s.Store.Begin(ctx)
	if err != nil {
		return err
	}
	if err := tx.AppendAudit(ctx, row); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

// ---------------------------------------------------------------------------
// In-memory store — the no-infra dev/test mode. Exists only behind this seam,
// is opt-in, and refuses to be constructed in a production posture.
// ---------------------------------------------------------------------------

// MemTransitionStore is the fail-closed in-memory TransitionStore. One Began
// transaction holds the mutex through Commit/Rollback, so a parallel CAS loser
// sees the winner's committed status and writes nothing.
type MemTransitionStore struct {
	mu       sync.Mutex
	statuses map[string]TenantStatus
	audit    []D9AuditRow
	begins   int
	commits  int
}

// NewMemTransitionStore constructs the fake store. It refuses to boot when the
// environment is production — a dev adapter must never silently serve prod.
func NewMemTransitionStore() (*MemTransitionStore, error) {
	if productionEnvironment() {
		return nil, fmt.Errorf("journey: refusing in-memory transition store in production posture")
	}
	return &MemTransitionStore{statuses: map[string]TenantStatus{}}, nil
}

// Seed sets a tenant's current status (test arrangement only).
func (m *MemTransitionStore) Seed(id string, status TenantStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.statuses[id] = status
}

// Status reads a tenant's current status.
func (m *MemTransitionStore) Status(id string) (TenantStatus, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.statuses[id]
	return s, ok
}

// AuditRows returns a snapshot of committed receipt rows.
func (m *MemTransitionStore) AuditRows() []D9AuditRow {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]D9AuditRow, len(m.audit))
	copy(out, m.audit)
	return out
}

// TxCounts returns (begins, commits) for the single-transaction assertion.
func (m *MemTransitionStore) TxCounts() (int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.begins, m.commits
}

func (m *MemTransitionStore) Begin(context.Context) (TransitionTx, error) {
	m.mu.Lock()
	m.begins++
	return &memTransitionTx{store: m}, nil
}

type memTransitionTx struct {
	store       *MemTransitionStore
	staged      map[string]TenantStatus
	stagedAudit []D9AuditRow
	done        bool
}

func (tx *memTransitionTx) CASStatus(_ context.Context, tenantID string, from, to TenantStatus) (int64, error) {
	cur, ok := tx.store.statuses[tenantID]
	if !ok || cur != from {
		return 0, nil
	}
	if tx.staged == nil {
		tx.staged = map[string]TenantStatus{}
	}
	tx.staged[tenantID] = to
	return 1, nil
}

func (tx *memTransitionTx) AppendAudit(_ context.Context, row D9AuditRow) error {
	tx.stagedAudit = append(tx.stagedAudit, row)
	return nil
}

func (tx *memTransitionTx) Commit(context.Context) error {
	if tx.done {
		return fmt.Errorf("journey: tx already closed")
	}
	for id, status := range tx.staged {
		tx.store.statuses[id] = status
	}
	tx.store.audit = append(tx.store.audit, tx.stagedAudit...)
	tx.store.commits++
	tx.done = true
	tx.store.mu.Unlock()
	return nil
}

func (tx *memTransitionTx) Rollback(context.Context) error {
	if tx.done {
		return nil
	}
	tx.done = true
	tx.store.mu.Unlock()
	return nil
}
