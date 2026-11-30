// TKT-368g / ADR-049 D1/D3/D5, ADR-002 — the durable-carrier seam consumed
// from TKT-368a.
//
// TKT-368a owns the real Temporal SDK client, worker, registration, namespace
// binding and retry policy. This ticket consumes ONLY the interface below:
// the request path enqueues an opaque envelope and bound-polls its terminal
// class; the workflow body commits every edge through the combined seam. No
// SDK call, worker registration or namespace binding is fabricated here.
//
// Two no-infra adapters live behind this seam. InMemoryCarrier is the fake the
// suite drives (manual or auto-run); serviceCarrier is the Half-1 in-process
// fallback for a Service with no explicit carrier. Both refuse to boot in a
// production posture — neither is a durability claim.
package journey

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/config"
)

// LifecycleNamespace is the shared Temporal namespace (ADR-002 :41): one
// namespace for every tenant, never a per-tenant namespace. The literal lives
// in the config seam (TKT-368a AC13); this alias keeps 368g's callers stable
// while the real worker binds cfg.TemporalNamespace from that same seam.
const LifecycleNamespace = config.TemporalNamespacePinned

// TransitionEnvelope is the ONLY thing that crosses the SDK boundary. It is
// opaque bytes: no named PII field, no card data, no identity record is visible
// at the carrier seam (ADR-002 history privacy, ADR-049 D3).
type TransitionEnvelope []byte

// transitionCommand is the in-process decoding of an envelope. It never
// leaves the process and is never serialized with PII: ids, status tokens,
// an audit class and a tri-state fact only.
type transitionCommand struct {
	TenantID string
	Slug     string // non-PII routing label; needed by the after-commit event
	From     TenantStatus
	To       TenantStatus
	Class    string
	Fact     Fact
}

// EncodeTransitionCommand produces an opaque carrier envelope.
func EncodeTransitionCommand(spec TransitionSpec) (TransitionEnvelope, error) {
	b, err := json.Marshal(transitionCommand{
		TenantID: spec.TenantID,
		Slug:     spec.Slug,
		From:     spec.From,
		To:       spec.To,
		Class:    spec.Class,
		Fact:     spec.Fact,
	})
	if err != nil {
		return nil, err
	}
	return TransitionEnvelope(b), nil
}

// DecodeTransitionCommand is the SDK-boundary validator: garbage in refuses
// closed (no transition is attempted on an undecidable envelope).
func DecodeTransitionCommand(env TransitionEnvelope) (TransitionSpec, error) {
	var cmd transitionCommand
	if err := json.Unmarshal(env, &cmd); err != nil {
		return TransitionSpec{}, fmt.Errorf("journey: opaque envelope decode: %w", err)
	}
	if cmd.TenantID == "" || cmd.From == "" || cmd.To == "" || !IsRegisteredTransitionClass(cmd.Class) {
		return TransitionSpec{}, fmt.Errorf("journey: opaque envelope fails boundary validation")
	}
	return TransitionSpec{TenantID: cmd.TenantID, Slug: cmd.Slug, From: cmd.From, To: cmd.To, Class: cmd.Class, Fact: cmd.Fact}, nil
}

// CarrierReceipt identifies one enqueued workflow execution. RunID is opaque;
// WorkflowID is the deterministic dedup identity from WorkflowIDForTenant.
type CarrierReceipt struct {
	WorkflowID string
	RunID      string
}

// LifecycleCarrier is the seam TKT-368a implements with a Temporal client.
// Enqueue must be fast and non-blocking; AwaitTerminal bound-polls using ctx
// and refuses (ctx error) on an unbounded wait.
type LifecycleCarrier interface {
	Enqueue(ctx context.Context, envelope TransitionEnvelope) (CarrierReceipt, error)
	AwaitTerminal(ctx context.Context, receipt CarrierReceipt) (TransitionEnvelope, error)
}

// LifecycleDeps are the workflow's injected dependencies. The workflow owns
// no SDK and no direct store call — only the seam and the post-commit emit.
type LifecycleDeps struct {
	Seam *CombinedSeam
	// JourneyAudit is the TKT-316m emitter target. Nil disables the emit with
	// a stderr warning; the D9 receipt is still committed by the seam.
	JourneyAudit audit.AuditLogger
	// Now stamps the commit boundary for the projection event.
	Now func() time.Time
	// Recorder, when set, observes ordering markers ("commit",
	// "journey_step_completed") for the D6 ordering proof.
	Recorder func(marker string)
}

func (d LifecycleDeps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d LifecycleDeps) record(marker string) {
	if d.Recorder != nil {
		d.Recorder(marker)
	}
}

// transitionResult is the opaque workflow output payload.
type transitionResult struct {
	Verdict string
	Code    string
	From    string
	To      string
}

// RunLifecycleWorkflow is the deterministic workflow body. It decodes the
// opaque input, applies the combined seam, and emits JourneyStepCompleted only
// AFTER the seam committed — never co-transactionalised with the D9 row (D6).
// A refused edge writes no projection event.
func RunLifecycleWorkflow(ctx context.Context, envelope TransitionEnvelope, deps LifecycleDeps) TransitionEnvelope {
	spec, err := DecodeTransitionCommand(envelope)
	if err != nil {
		return mustEncodeResult(transitionResult{Verdict: TerminalRefused, Code: CodeInvalidTransition})
	}
	verdict, err := deps.Seam.Apply(ctx, spec)
	if err != nil || verdict.Refusal {
		code := verdict.Code
		if code == "" {
			code = SeamRefusalAuditFailed
		}
		return mustEncodeResult(transitionResult{
			Verdict: TerminalRefused, Code: code, From: string(spec.From), To: string(spec.To),
		})
	}
	deps.record("commit")
	emitJourneyStepCompleted(ctx, deps.JourneyAudit, journeyStepTransition{
		tenantID:    spec.TenantID,
		slug:        spec.Slug,
		from:        spec.From,
		to:          spec.To,
		committedAt: verdict.CommittedAt,
		actorType:   audit.ActorTypeSystem,
	})
	deps.record("journey_step_completed")
	return mustEncodeResult(transitionResult{Verdict: TerminalTransitioned, From: string(spec.From), To: string(spec.To)})
}

func mustEncodeResult(r transitionResult) TransitionEnvelope {
	b, _ := json.Marshal(r) // fixed struct of strings: cannot fail
	return TransitionEnvelope(b)
}

// DecodeTransitionResult validates an opaque workflow output.
func DecodeTransitionResult(env TransitionEnvelope) (transitionResult, error) {
	var r transitionResult
	if err := json.Unmarshal(env, &r); err != nil {
		return transitionResult{}, err
	}
	return r, nil
}

// ---------------------------------------------------------------------------
// In-memory transport fake (no-infra dev/test mode, fail-closed in prod).
// ---------------------------------------------------------------------------

type carrierRun struct {
	envelope TransitionEnvelope
	result   TransitionEnvelope
	done     bool
}

// InMemoryCarrier is the fake Temporal transport. With AutoRun=false the test
// drives RunTerminal explicitly, so it can assert the row is unchanged between
// enqueue and the workflow's terminal class. With AutoRun=true it runs the
// workflow body inside Enqueue — the dev fallback behind a Service that has no
// explicit carrier.
type InMemoryCarrier struct {
	mu       sync.Mutex
	Deps     LifecycleDeps
	AutoRun  bool
	Down     bool
	enqueued []TransitionEnvelope
	runs     map[string]*carrierRun
}

var _ LifecycleCarrier = (*InMemoryCarrier)(nil)

// NewInMemoryCarrier constructs the fake transport. It refuses to boot in a
// production posture: a fake must never silently serve production traffic.
func NewInMemoryCarrier(deps LifecycleDeps, autoRun bool) (*InMemoryCarrier, error) {
	if productionEnvironment() {
		return nil, fmt.Errorf("journey: refusing in-memory transition carrier in production posture")
	}
	return &InMemoryCarrier{Deps: deps, AutoRun: autoRun, runs: map[string]*carrierRun{}}, nil
}

func (c *InMemoryCarrier) Enqueue(_ context.Context, envelope TransitionEnvelope) (CarrierReceipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Down {
		return CarrierReceipt{}, ErrEngineDown
	}
	spec, err := DecodeTransitionCommand(envelope)
	if err != nil {
		return CarrierReceipt{}, err
	}
	wid := WorkflowIDForTenant(spec.TenantID)
	run := &carrierRun{envelope: envelope}
	c.runs[wid] = run
	c.enqueued = append(c.enqueued, envelope)
	receipt := CarrierReceipt{WorkflowID: wid, RunID: "inmem-" + wid}
	if c.AutoRun {
		run.result = RunLifecycleWorkflow(context.Background(), run.envelope, c.Deps)
		run.done = true
	}
	return receipt, nil
}

// AwaitTerminal bound-polls the run's terminal class. The ctx deadline is the
// bound: an unbounded wait is never performed by this adapter on its own —
// the request path supplies the deadline (Config.TransitionPollTimeout).
func (c *InMemoryCarrier) AwaitTerminal(ctx context.Context, receipt CarrierReceipt) (TransitionEnvelope, error) {
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		c.mu.Lock()
		if run, ok := c.runs[receipt.WorkflowID]; ok && run.done {
			out := run.result
			c.mu.Unlock()
			return out, nil
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// RunTerminal drives one enqueued execution. Tests use it with AutoRun=false
// to observe the two-phase enqueue/commit boundary.
func (c *InMemoryCarrier) RunTerminal(ctx context.Context, receipt CarrierReceipt) (TransitionEnvelope, error) {
	c.mu.Lock()
	run, ok := c.runs[receipt.WorkflowID]
	if !ok {
		c.mu.Unlock()
		return nil, fmt.Errorf("journey: unknown workflow %q", receipt.WorkflowID)
	}
	if run.done {
		out := run.result
		c.mu.Unlock()
		return out, nil
	}
	run.result = RunLifecycleWorkflow(ctx, run.envelope, c.Deps)
	run.done = true
	out := run.result
	c.mu.Unlock()
	return out, nil
}

// Enqueued returns a snapshot of the opaque envelopes the transport received.
func (c *InMemoryCarrier) Enqueued() []TransitionEnvelope {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]TransitionEnvelope, len(c.enqueued))
	copy(out, c.enqueued)
	return out
}

// SetDown toggles the engine-down posture (fail-closed refusal at enqueue).
func (c *InMemoryCarrier) SetDown(down bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Down = down
}

// ---------------------------------------------------------------------------
// Service fallback carrier — the Half-1 in-process dev mode.
// ---------------------------------------------------------------------------

// stderrReceiptSink is the observable dev fallback for the D9 receipt when no
// durable sink is wired. It prints only the closed tuple — no PII.
type stderrReceiptSink struct{}

func (stderrReceiptSink) Log(_ context.Context, action string, _ audit.Actor, _ audit.Resource, opts ...audit.Option) error {
	o := audit.CaptureOptions(opts...)
	fmt.Fprintf(os.Stderr, "[journey] TKT-368g D9 receipt: action=%s tuple=%v\n", action, o.OutboxFields)
	return nil
}

// tenantStoreTransitionStore adapts the existing TenantStore to the combined
// seam for the in-process dev mode. It is NOT used by the real (TKT-368a)
// carrier — that one uses BunTransitionStore. Status is staged on a copy and
// persisted at Commit; the receipt is written through the injected sink on
// the same handle. Where a real DB transaction is available the Bun adapter
// gives the same contract with true atomicity.
type tenantStoreTransitionStore struct {
	tenants  TenantStore
	receipts auditSink
}

var _ TransitionStore = (*tenantStoreTransitionStore)(nil)

func (s *tenantStoreTransitionStore) Begin(context.Context) (TransitionTx, error) {
	return &tenantStoreTransitionTx{store: s}, nil
}

type tenantStoreTransitionTx struct {
	store   *tenantStoreTransitionStore
	staged  *Tenant
	receipt []D9AuditRow
	done    bool
}

func (tx *tenantStoreTransitionTx) CASStatus(ctx context.Context, tenantID string, from, to TenantStatus) (int64, error) {
	t, err := tx.store.tenants.FindByID(ctx, tenantID)
	if err != nil || t == nil {
		return 0, nil // missing row ⇒ zero rows affected ⇒ fail closed
	}
	if t.Status != from {
		return 0, nil
	}
	next := *t
	next.Status = to
	next.UpdatedAt = time.Now()
	tx.staged = &next
	return 1, nil
}

func (tx *tenantStoreTransitionTx) AppendAudit(_ context.Context, row D9AuditRow) error {
	tx.receipt = append(tx.receipt, row)
	return nil
}

func (tx *tenantStoreTransitionTx) Commit(ctx context.Context) error {
	if tx.done {
		return fmt.Errorf("journey: tx already closed")
	}
	if tx.staged != nil {
		if err := tx.store.tenants.Update(ctx, tx.staged); err != nil {
			tx.done = true
			return err
		}
	}
	sink := tx.store.receipts
	if sink == nil {
		sink = stderrReceiptSink{}
	}
	for _, row := range tx.receipt {
		if err := emitTransitionReceipt(ctx, sink, transitionReceipt{
			TenantID: row.TenantID,
			Class:    row.Class,
			Effect:   row.Effect,
			Verdict:  row.Verdict,
		}, row.Verdict == VerdictRefused); err != nil {
			tx.done = true
			return err
		}
	}
	tx.done = true
	return nil
}

func (tx *tenantStoreTransitionTx) Rollback(context.Context) error {
	tx.done = true
	return nil
}

// serviceCarrier is the no-infra fallback used when Service.Carrier is nil.
// It refuses to boot in production — a real carrier must be wired (TKT-368a)
// before this build may claim durability.
type serviceCarrier struct {
	svc *Service
}

func (s *Service) lifecycleCarrier() (LifecycleCarrier, error) {
	if s.Carrier != nil {
		return s.Carrier, nil
	}
	if productionEnvironment() {
		return nil, fmt.Errorf("%w: no durable lifecycle carrier wired", ErrEngineDown)
	}
	return &serviceCarrier{svc: s}, nil
}

func (c *serviceCarrier) Enqueue(ctx context.Context, envelope TransitionEnvelope) (CarrierReceipt, error) {
	if productionEnvironment() {
		return CarrierReceipt{}, ErrEngineDown
	}
	spec, err := DecodeTransitionCommand(envelope)
	if err != nil {
		return CarrierReceipt{}, err
	}
	receipts := c.svc.TransitionReceipts
	if receipts == nil {
		receipts = stderrReceiptSink{}
	}
	seam := &CombinedSeam{
		Store:  &tenantStoreTransitionStore{tenants: c.svc.Tenants, receipts: receipts},
		Alerts: c.svc.TransitionAlerts,
	}
	result := RunLifecycleWorkflow(ctx, envelope, LifecycleDeps{
		Seam:         seam,
		JourneyAudit: c.svc.JourneyAudit,
		Now:          c.svc.ClockNow,
	})
	wid := WorkflowIDForTenant(spec.TenantID)
	// RunID is opaque by contract: the in-process adapter carries the already
	// computed terminal envelope there so the carrier stays stateless and
	// race-free without a shared map on Service.
	return CarrierReceipt{WorkflowID: wid, RunID: base64.RawURLEncoding.EncodeToString(result)}, nil
}

// AwaitTerminal for the in-process carrier returns the already-computed
// terminal envelope. The wait is bounded by the caller ctx for interface
// conformance even though no asynchronous work remains.
func (c *serviceCarrier) AwaitTerminal(ctx context.Context, receipt CarrierReceipt) (TransitionEnvelope, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := base64.RawURLEncoding.DecodeString(receipt.RunID)
	if err != nil {
		return nil, fmt.Errorf("journey: in-process carrier receipt decode: %w", err)
	}
	return TransitionEnvelope(out), nil
}

var _ LifecycleCarrier = (*serviceCarrier)(nil)
