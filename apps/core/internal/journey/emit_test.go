// TKT-316m — `journey-step-completed-emitted-once-per-transition`
// (ADR-041d Enforcement surface, :190).
//
// Exactly one JourneyStepCompleted carrier row per committed transition
// across all six sites (Implementation details 3): CompleteTenant's
// commit, the CompleteTenant provision-start failure leg, RetryTenant's
// commit, the RetryTenant failure leg, ReapAbandoned's commit, and
// SettleTenantRow's settle. Failure legs emit only when the persist call
// committed — a failed write emits nothing. Replay emits nothing. A no-op
// read emits none.
package journey

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/audit"
)

// captureJourneyAudit records rows minted by this build: action, actor,
// resource, stage, metadata, and the outbox-payload fields (the additive
// WithOutboxPayloadFields passthrough — the outbox_payload-only keys, by
// way of CaptureOptions). The signature stays exactly AuditLogger's —
// no widening. The metadata seam is additionally covered by its own unit
// test below (journeyStepCompletedMetadata is a pure function).
type captureJourneyAudit struct {
	mu   sync.Mutex
	rows []capturedJourneyRow
	fail error
}

type capturedJourneyRow struct {
	action   string
	actor    audit.Actor
	resource audit.Resource
	// stage is the WithStage universal D2 name (e.g. "complete").
	stage string
	// md is the WithMetadata base envelope + event_id, copied at capture.
	md map[string]interface{}
	// outboxPayload is the WithOutboxPayloadFields additive delta only —
	// the from_stage/to_stage keys that ride the outbox payload and never
	// the persisted row. Pre-existing payload keys are not visible here.
	outboxPayload map[string]interface{}
	// outcome is the WithOutcome value ("success" on every minted row).
	outcome string
}

func newCaptureJourneyAudit() *captureJourneyAudit { return &captureJourneyAudit{} }

func (c *captureJourneyAudit) Log(_ context.Context, action string, actor audit.Actor, resource audit.Resource, opts ...audit.Option) error {
	if c.fail != nil {
		return c.fail
	}
	o := audit.CaptureOptions(opts...)
	var md map[string]interface{}
	if o.Metadata != nil {
		md = make(map[string]interface{}, len(o.Metadata))
		for k, v := range o.Metadata {
			md[k] = v
		}
	}
	var outboxPayload map[string]interface{}
	if o.OutboxFields != nil {
		outboxPayload = make(map[string]interface{}, len(o.OutboxFields))
		for k, v := range o.OutboxFields {
			outboxPayload[k] = v
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows = append(c.rows, capturedJourneyRow{
		action:        action,
		actor:         actor,
		resource:      resource,
		stage:         o.Stage,
		md:            md,
		outboxPayload: outboxPayload,
		outcome:       o.Outcome,
	})
	return nil
}

func (c *captureJourneyAudit) Verify(context.Context, uuid.UUID) (bool, error) { return true, nil }

func (c *captureJourneyAudit) snapshot() []capturedJourneyRow {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]capturedJourneyRow(nil), c.rows...)
	return out
}

type failingProvisionStarter struct{ err error }

func (f failingProvisionStarter) StartProvisioning(context.Context, TenantRef) error {
	return f.err
}

type failCompleteProvisioningTenantStore struct {
	*MemTenantStore
	failOnStatus TenantStatus
}

func (s failCompleteProvisioningTenantStore) Update(ctx context.Context, t *Tenant) error {
	if t.Status == s.failOnStatus {
		return errors.New("boom: injected persist failure")
	}
	return s.MemTenantStore.Update(ctx, t)
}

func newEmitFixture(t *testing.T) (*testFixture, *captureJourneyAudit) {
	t.Helper()
	f := newFixture()
	cap := newCaptureJourneyAudit()
	f.svc.JourneyAudit = cap
	return f, cap
}

func TestJourneyStepCompletedEmittedOncePerTransition(t *testing.T) {
	t.Run("journey-step-completed-emitted-once-per-transition", func(t *testing.T) {
		ctx := context.Background()

		t.Run("complete tenant commit emits wizard to provisioning", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			id := createWizard(t, f, "acme")
			sess := boundSess(id)
			out, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-1")
			if err != nil {
				t.Fatalf("CompleteTenant = %v (%d)", err, code)
			}
			if out.Status != StatusProvisioning {
				t.Fatalf("status = %q", out.Status)
			}
			rows := cap.snapshot()
			if len(rows) != 1 {
				t.Fatalf("emitted %d carrier rows, want exactly 1", len(rows))
			}
			if rows[0].action != "tenant.provisioning_started" {
				t.Errorf("action = %q, want tenant.provisioning_started", rows[0].action)
			}
			// TKT-368g: the transition is committed by the durable workflow
			// body, which emits as the system actor — the caller's subject is
			// deliberately not carried in the opaque envelope (ADR-002 history
			// privacy: no identity record in Temporal history).
			if rows[0].actor.Type != audit.ActorTypeSystem || rows[0].actor.ID != "" {
				t.Errorf("actor = %+v, want system with no identity record", rows[0].actor)
			}
			if rows[0].resource.Type != "tenant" || rows[0].resource.ID != id {
				t.Errorf("resource = %+v, want tenant/%s", rows[0].resource, id)
			}
		})

		t.Run("complete tenant provision-start failure persists and emits provisioning_failed", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			id := createWizard(t, f, "acme")
			f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down")}
			sess := boundSess(id)
			_, _, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-1")
			if AsJourneyError(err) == nil || AsJourneyError(err).Code != CodeProvisionStartFailed {
				t.Fatalf("CompleteTenant = %v, want CodeProvisionStartFailed", err)
			}
			rows := cap.snapshot()
			if len(rows) != 2 {
				t.Fatalf("emitted %d carrier rows, want 2 (provisioning commit + provisioning_failed commit)", len(rows))
			}
			if rows[0].action != "tenant.provisioning_started" {
				t.Errorf("rows[0].action = %q, want tenant.provisioning_started", rows[0].action)
			}
			if rows[1].action != "tenant.provisioning_failed" {
				t.Errorf("rows[1].action = %q, want tenant.provisioning_failed", rows[1].action)
			}
		})

		t.Run("complete tenant provision-start failure persist-failure emits nothing on the failure leg", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			id := createWizard(t, f, "acme")
			f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down")}
			f.svc.Tenants = failCompleteProvisioningTenantStore{f.tn, StatusProvisioningFailed}
			sess := boundSess(id)
			_, _, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-1")
			if AsJourneyError(err) == nil || AsJourneyError(err).Code != CodeProvisionStartFailed {
				t.Fatalf("CompleteTenant = %v, want CodeProvisionStartFailed", err)
			}
			rows := cap.snapshot()
			if len(rows) != 1 {
				t.Fatalf("emitted %d carrier rows, want 1 (the commit emitted; the failed persist must emit nothing)", len(rows))
			}
			if rows[0].action != "tenant.provisioning_started" {
				t.Errorf("rows[0].action = %q, want tenant.provisioning_started", rows[0].action)
			}
		})

		t.Run("retry tenant commit emits provisioning and failure leg emits provisioning_failed", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			id := createWizard(t, f, "acme")
			f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down")}
			sess := boundSess(id)
			if _, _, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-1"); err == nil {
				t.Fatal("CompleteTenant with failing provisioner must 502")
			}
			rowsAfterComplete := len(cap.snapshot())

			// Retry with a failing provisioner: the commit lands
			// (provisioning_started) then the failure leg commits
			// (provisioning_failed).
			f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down again")}
			if _, _, err := f.svc.RetryTenant(ctx, sess, "acme", "idem-2"); AsJourneyError(err) == nil || AsJourneyError(err).Code != CodeProvisionStartFailed {
				t.Fatalf("RetryTenant failing provisioner = %v, want CodeProvisionStartFailed", err)
			}
			rows := cap.snapshot()[rowsAfterComplete:]
			if len(rows) != 2 {
				t.Fatalf("retry failure rows = %+v, want [tenant.provisioning_started tenant.provisioning_failed]", rows)
			}
			if rows[0].action != "tenant.provisioning_started" || rows[1].action != "tenant.provisioning_failed" {
				t.Errorf("retry failure actions = [%q %q], want [tenant.provisioning_started tenant.provisioning_failed]", rows[0].action, rows[1].action)
			}

			// Retry with a working provisioner: 202, one row.
			f.svc.Provisioner = &NoopProvisionStarter{}
			if _, _, err := f.svc.RetryTenant(ctx, sess, "acme", "idem-3"); err != nil {
				t.Fatalf("RetryTenant: %v", err)
			}
			rows = cap.snapshot()[rowsAfterComplete:]
			if len(rows) != 3 || rows[2].action != "tenant.provisioning_started" {
				t.Fatalf("rows since complete = %+v, want last=tenant.provisioning_started", rows)
			}
		})

		t.Run("reap abandoned emits abandoned for each reaped row", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			createWizard(t, f, "acme")
			// Make the row stale: reap cutoff = clock - reservationTTL.
			stale := f.now.Add(-7 * 24 * time.Hour)
			got, err := f.tn.FindBySlug(ctx, "acme")
			if err != nil {
				t.Fatal(err)
			}
			got.UpdatedAt = stale
			got.CreatedAt = stale
			if err := f.tn.Update(ctx, got); err != nil {
				t.Fatal(err)
			}
			n, err := f.svc.ReapAbandoned(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Fatalf("reaped = %d, want 1", n)
			}
			rows := cap.snapshot()
			if len(rows) != 1 {
				t.Fatalf("emitted %d carrier rows, want exactly 1 for the reaped row", len(rows))
			}
			if rows[0].action != "tenant.updated" {
				t.Errorf("action = %q, want tenant.updated (abandoned rider token; existing registry)", rows[0].action)
			}
			if rows[0].actor.Type != audit.ActorTypeSystem {
				t.Errorf("actor = %+v, want system (reap is a system sweep)", rows[0].actor)
			}
		})

		t.Run("settle success emits nothing; failure emits provisioning_failed (TKT-380)", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			_ = createWizard(t, f, "acme")
			store := f.tn
			row, err := store.FindBySlug(ctx, "acme")
			if err != nil {
				t.Fatal(err)
			}
			row.Status = StatusProvisioning
			if err := store.Update(ctx, row); err != nil {
				t.Fatal(err)
			}
			in := ProvisionWorkflowInput{TenantID: row.ID, Slug: row.Slug}
			if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: true}, f.svc.JourneyAudit); err != nil {
				t.Fatal(err)
			}
			rows := cap.snapshot()
			// TKT-380: the success terminal is the invite step's write
			// (D9 provisioning_completion receipt, pinned in
			// invite_finalize_test.go). SettleTenantRow writes no status and
			// emits no projection on its success leg.
			if len(rows) != 0 {
				t.Fatalf("settle success rows = %+v, want 0", rows)
			}

			// Failure settle on a fresh provisioning row still emits.
			row2 := *row
			row2.Status = StatusProvisioning
			if err := store.Update(ctx, &row2); err != nil {
				t.Fatal(err)
			}
			if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: false}, f.svc.JourneyAudit); err != nil {
				t.Fatal(err)
			}
			rows = cap.snapshot()
			if len(rows) != 1 || rows[0].action != "tenant.provisioning_failed" {
				t.Fatalf("failure-settle rows = %+v, want exactly [tenant.provisioning_failed]", rows)
			}
		})

		t.Run("settle redelivery is a no-op and emits nothing", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			_ = createWizard(t, f, "acme")
			store := f.tn
			row, err := store.FindBySlug(ctx, "acme")
			if err != nil {
				t.Fatal(err)
			}
			row.Status = StatusActive // already left provisioning
			if err := store.Update(ctx, row); err != nil {
				t.Fatal(err)
			}
			in := ProvisionWorkflowInput{TenantID: row.ID, Slug: row.Slug}
			if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: true}, f.svc.JourneyAudit); err != nil {
				t.Fatal(err)
			}
			if rows := cap.snapshot(); len(rows) != 0 {
				t.Fatalf("redelivered settle emitted %d rows, want 0", len(rows))
			}
		})

		t.Run("settle store-failure commits nothing and emits nothing", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			createWizard(t, f, "acme")
			// TKT-380: the success leg no longer persists a status; exercise
			// the still-writing failure leg, whose persisted status must
			// surface a store failure and emit nothing.
			store := failCompleteProvisioningTenantStore{f.tn, StatusProvisioningFailed}
			row, err := f.tn.FindBySlug(ctx, "acme")
			if err != nil {
				t.Fatal(err)
			}
			row.Status = StatusProvisioning
			if err := f.tn.Update(ctx, row); err != nil {
				t.Fatal(err)
			}
			in := ProvisionWorkflowInput{TenantID: row.ID, Slug: row.Slug}
			if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: false}, f.svc.JourneyAudit); err == nil {
				t.Fatal("store failure must surface")
			}
			if rows := cap.snapshot(); len(rows) != 0 {
				t.Fatalf("failed settle persist emitted %d rows, want 0", len(rows))
			}
		})

		t.Run("idempotent replay emits no additional event", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			id := createWizard(t, f, "acme")
			sess := boundSess(id)
			if _, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-replay"); err != nil || code != 202 {
				t.Fatalf("CompleteTenant = %v (%d)", err, code)
			}
			before := len(cap.snapshot())
			out, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-replay")
			if err != nil {
				t.Fatalf("replay CompleteTenant = %v", err)
			}
			if code != 200 { // replayed outcome stored as 200
				t.Errorf("replay code = %d, want 200", code)
			}
			_ = out
			if got := len(cap.snapshot()) - before; got != 0 {
				t.Fatalf("replay minted %d carrier rows, want 0", got)
			}
		})

		t.Run("no-op read emits nothing", func(t *testing.T) {
			f, cap := newEmitFixture(t)
			id := createWizard(t, f, "acme")
			sess := boundSess(id)
			if _, err := f.svc.GetStatus(ctx, sess, "acme"); err != nil {
				t.Fatal(err)
			}
			if rows := cap.snapshot(); len(rows) != 0 {
				t.Fatalf("a no-op read emitted %d rows", len(rows))
			}
		})
	})
}

func TestJourneyStepEventIDDerivationPinned(t *testing.T) {
	// details 4 / AC5 verbatim:
	//   event_id = SHA256("tenant:"+tenant_id+"|slug:"+slug+"|stage:"+
	//              to_stage+"|committed_at:"+<row-write clock>)
	// The hook computes nothing; the row-write site derives. Deterministic
	// in its committed inputs; never derived from audit bytes or user input.
	committed := time.Date(2026, 11, 15, 12, 0, 0, 123456789, time.UTC)
	got := journeyStepEventID("t-1", "acme", StageProvisioning, committed)
	sum := sha256.Sum256([]byte("tenant:t-1|slug:acme|stage:provisioning|committed_at:" + committed.UTC().Format(time.RFC3339Nano)))
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("event_id = %s, want %s (pin drift)", got, want)
	}
	// Same replay ⇒ same digest.
	if again := journeyStepEventID("t-1", "acme", StageProvisioning, committed); again != got {
		t.Fatal("same committed stamp must yield the same digest")
	}
	// Any committed-input change re-digests.
	for _, tc := range []struct {
		name        string
		tenantID    string
		slug        string
		stage       Stage
		committedAt time.Time
	}{
		{"different tenant", "t-2", "acme", StageProvisioning, committed},
		{"different slug", "t-1", "other", StageProvisioning, committed},
		{"different stage", "t-1", "acme", StageProvisioningFailed, committed},
		{"different stamp", "t-1", "acme", StageProvisioning, committed.Add(time.Nanosecond)},
	} {
		if id := journeyStepEventID(tc.tenantID, tc.slug, tc.stage, tc.committedAt); id == got {
			t.Errorf("%s: digest unchanged — derivation is not a pure function of committed inputs", tc.name)
		}
	}
}

func TestJourneyStepCompletedMetadataBaseEnvelopePlusEventIDOnly(t *testing.T) {
	// details 6: metadata additions are limited to the journey base
	// envelope (slug, tenant_id, request_id?) plus event_id — nothing else.
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-request-id", "req-42"))
	md := journeyStepCompletedMetadata(ctx, "acme", "t-1", strings.Repeat("a", 64))
	keys := map[string]bool{}
	for k := range md {
		keys[k] = true
	}
	for _, want := range []string{"slug", "tenant_id", "request_id", "event_id"} {
		if !keys[want] {
			t.Errorf("metadata missing %q: %v", want, md)
		}
	}
	if len(md) != 4 {
		t.Errorf("metadata carries %d keys, want exactly 4 (base envelope + event_id): %v", len(md), md)
	}
	if md["request_id"] != "req-42" {
		t.Errorf("request_id = %v", md["request_id"])
	}
	// Detached ctx (settle/reap) carries no request_id.
	md = journeyStepCompletedMetadata(context.Background(), "acme", "t-1", strings.Repeat("a", 64))
	if _, present := md["request_id"]; present {
		t.Errorf("detached context must not mint a request_id: %v", md)
	}
	if len(md) != 3 {
		t.Errorf("detached metadata carries %d keys, want 3", len(md))
	}
	// The minted row satisfies the tuple/class-mask conformance gate.
	if err := audit.ValidateJourneyEventRow("tenant.provisioning_started", md); err != nil {
		t.Fatalf("minted metadata fails conformance: %v", err)
	}
}

func TestEmitJourneyStepCompletedConformanceGateRefusesBadLoggerInput(t *testing.T) {
	// Fail-closed on the emit itself: an unmapped wire status warns and
	// mints nothing — never a guessed carrier.
	cap := newCaptureJourneyAudit()
	emitJourneyStepCompleted(context.Background(), cap, journeyStepTransition{
		tenantID: "t-1", slug: "acme", from: StatusDeleted, to: StatusDeleted,
		committedAt: time.Now(), actorType: audit.ActorTypeSystem,
	})
	if rows := cap.snapshot(); len(rows) != 0 {
		t.Fatalf("unmapped stage minted %d rows, want 0", len(rows))
	}

	// A nil logger warns and mints nothing (never panics).
	emitJourneyStepCompleted(context.Background(), nil, journeyStepTransition{
		tenantID: "t-1", slug: "acme", from: StatusWizardInProgress, to: StatusProvisioning,
		committedAt: time.Now(), actorType: audit.ActorTypeSystem,
	})
}

// TestEmitJourneyStepCompletedPhase1Terminal pins the TKT-380 QA follow-up
// end-to-end: a committed transition into the Phase 1 terminal
// `pending_accept` must mint exactly one carrier row. Before the fix this
// failed closed at UniversalStageFor (no D2 mapping); with new stage names it
// would still fail at the registry gate — both halves must hold.
func TestEmitJourneyStepCompletedPhase1Terminal(t *testing.T) {
	cap := newCaptureJourneyAudit()
	emitJourneyStepCompleted(context.Background(), cap, journeyStepTransition{
		tenantID: "t-pa", slug: "acme", from: StatusProvisioning, to: StatusPendingAccept,
		committedAt: time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC), actorType: audit.ActorTypeSystem,
	})
	rows := cap.snapshot()
	if len(rows) != 1 {
		t.Fatalf("pending_accept emitted %d carrier rows, want exactly 1", len(rows))
	}
	row := rows[0]
	if row.action != "tenant.provisioning_completed" {
		t.Errorf("action = %q, want tenant.provisioning_completed", row.action)
	}
	if row.stage != string(StagePendingAccept) {
		t.Errorf("stage = %q, want %q", row.stage, StagePendingAccept)
	}
	if row.outboxPayload["from_stage"] != string(StageProvisioning) {
		t.Errorf("from_stage = %v, want %q", row.outboxPayload["from_stage"], StageProvisioning)
	}
	if row.outboxPayload["to_stage"] != string(StagePendingAccept) {
		t.Errorf("to_stage = %v, want %q", row.outboxPayload["to_stage"], StagePendingAccept)
	}
}

// TestCaptureJourneyAuditFromStageToStage pins the stage pair on every
// carrier row minted at the six commit sites enumerated in Implementation
// details 3. It is the regression fence for A-1: at HEAD-before-the-fix the
// settle site captured prevStatus AFTER the reassignment and minted
// from_stage == to_stage (complete->complete / provisioning_failed->
// provisioning_failed) — non-transitions the QA-stage review blocks closure
// on. Every assertion below fails on that defect class; they assert the
// exact universal D2 names, never merely presence, and never equal.
func TestCaptureJourneyAuditFromStageToStage(t *testing.T) {
	ctx := context.Background()

	assertStagePair := func(t *testing.T, row capturedJourneyRow, wantFrom, wantTo, wantAction string) {
		t.Helper()
		from, _ := row.outboxPayload["from_stage"].(string)
		to, _ := row.outboxPayload["to_stage"].(string)
		if from == "" || to == "" {
			t.Fatalf("outbox_payload missing from_stage/to_stage: %v", row.outboxPayload)
		}
		if from == to {
			t.Errorf("site minted a non-transition: from_stage == to_stage == %q", from)
		}
		if from != wantFrom || to != wantTo {
			t.Errorf("stage pair = %q -> %q, want %q -> %q", from, to, wantFrom, wantTo)
		}
		if row.action != wantAction {
			t.Errorf("action = %q, want %q", row.action, wantAction)
		}
		if row.stage != wantTo {
			t.Errorf("stage (WithStage) = %q, want the to_stage %q", row.stage, wantTo)
		}
		if got, _ := row.md["event_id"].(string); got == "" {
			t.Errorf("metadata missing event_id: %v", row.md)
		}
		if row.outcome != "success" {
			t.Errorf("outcome = %q, want success", row.outcome)
		}
	}

	t.Run("site 1 complete tenant commit: wizard_in_progress -> provisioning", func(t *testing.T) {
		f, cap := newEmitFixture(t)
		id := createWizard(t, f, "acme")
		sess := boundSess(id)
		if _, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-stage-1"); err != nil || code != 202 {
			t.Fatalf("CompleteTenant = %v (%d)", err, code)
		}
		rows := cap.snapshot()
		if len(rows) != 1 {
			t.Fatalf("emitted %d rows, want exactly 1", len(rows))
		}
		assertStagePair(t, rows[0], "wizard_in_progress", "provisioning", "tenant.provisioning_started")
	})

	t.Run("site 2 complete tenant provision-start failure leg: provisioning -> provisioning_failed", func(t *testing.T) {
		f, cap := newEmitFixture(t)
		id := createWizard(t, f, "acme")
		f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down")}
		sess := boundSess(id)
		_, _, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-stage-2")
		if AsJourneyError(err) == nil || AsJourneyError(err).Code != CodeProvisionStartFailed {
			t.Fatalf("CompleteTenant = %v, want CodeProvisionStartFailed", err)
		}
		rows := cap.snapshot()
		if len(rows) != 2 {
			t.Fatalf("emitted %d rows, want 2", len(rows))
		}
		assertStagePair(t, rows[0], "wizard_in_progress", "provisioning", "tenant.provisioning_started")
		assertStagePair(t, rows[1], "provisioning", "provisioning_failed", "tenant.provisioning_failed")
	})

	t.Run("site 3 retry tenant commit: provisioning_failed -> provisioning", func(t *testing.T) {
		f, cap := newEmitFixture(t)
		id := createWizard(t, f, "acme")
		sess := boundSess(id)
		f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down")}
		if _, _, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-stage-3a"); err == nil {
			t.Fatal("CompleteTenant with failing provisioner must fail")
		}
		f.svc.Provisioner = &NoopProvisionStarter{}
		if _, code, err := f.svc.RetryTenant(ctx, sess, "acme", "idem-stage-3b"); err != nil || code != 202 {
			t.Fatalf("RetryTenant = %v (%d)", err, code)
		}
		rows := cap.snapshot()
		if len(rows) != 3 {
			t.Fatalf("emitted %d rows, want 3", len(rows))
		}
		assertStagePair(t, rows[2], "provisioning_failed", "provisioning", "tenant.provisioning_started")
	})

	t.Run("site 4 retry tenant provision-start failure leg: provisioning -> provisioning_failed", func(t *testing.T) {
		f, cap := newEmitFixture(t)
		id := createWizard(t, f, "acme")
		sess := boundSess(id)
		f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down")}
		if _, _, err := f.svc.CompleteTenant(ctx, sess, "acme", "idem-stage-4a"); err == nil {
			t.Fatal("CompleteTenant with failing provisioner must fail")
		}
		f.svc.Provisioner = failingProvisionStarter{err: errors.New("infra down again")}
		if _, _, err := f.svc.RetryTenant(ctx, sess, "acme", "idem-stage-4b"); AsJourneyError(err) == nil || AsJourneyError(err).Code != CodeProvisionStartFailed {
			t.Fatalf("RetryTenant failing provisioner = %v, want CodeProvisionStartFailed", err)
		}
		rows := cap.snapshot()
		if len(rows) != 4 {
			t.Fatalf("emitted %d rows, want 4", len(rows))
		}
		assertStagePair(t, rows[2], "provisioning_failed", "provisioning", "tenant.provisioning_started")
		assertStagePair(t, rows[3], "provisioning", "provisioning_failed", "tenant.provisioning_failed")
	})

	t.Run("site 5 reap abandoned: wizard_in_progress -> abandoned", func(t *testing.T) {
		f, cap := newEmitFixture(t)
		createWizard(t, f, "acme")
		stale := f.now.Add(-7 * 24 * time.Hour)
		got, err := f.tn.FindBySlug(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		got.UpdatedAt = stale
		got.CreatedAt = stale
		if err := f.tn.Update(ctx, got); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.ReapAbandoned(ctx); err != nil {
			t.Fatal(err)
		}
		rows := cap.snapshot()
		if len(rows) != 1 {
			t.Fatalf("emitted %d rows, want exactly 1", len(rows))
		}
		assertStagePair(t, rows[0], "wizard_in_progress", "abandoned", "tenant.updated")
	})

	t.Run("site 6 settle success emits nothing (TKT-380: invite step owns the terminal)", func(t *testing.T) {
		f, cap := newEmitFixture(t)
		_ = createWizard(t, f, "acme")
		store := f.tn
		row, err := store.FindBySlug(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		row.Status = StatusProvisioning
		if err := store.Update(ctx, row); err != nil {
			t.Fatal(err)
		}
		in := ProvisionWorkflowInput{TenantID: row.ID, Slug: row.Slug}
		if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: true}, f.svc.JourneyAudit); err != nil {
			t.Fatal(err)
		}
		rows := cap.snapshot()
		// The legacy settle site used to write `active` and emit a
		// "provisioning -> complete" projection. TKT-380 retires both: the
		// invite step applies provisioning -> pending_accept through the
		// lifecycle seam, recording one D9 provisioning_completion receipt
		// (pinned in invite_finalize_test.go). SettleTenantRow's success leg
		// writes no status and emits no projection.
		if len(rows) != 0 {
			t.Fatalf("settle success emitted %d rows, want 0 (terminal is the invite step's)", len(rows))
		}
	})

	t.Run("site 6 settle failure: provisioning -> provisioning_failed", func(t *testing.T) {
		f, cap := newEmitFixture(t)
		_ = createWizard(t, f, "acme")
		store := f.tn
		row, err := store.FindBySlug(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		row.Status = StatusProvisioning
		if err := store.Update(ctx, row); err != nil {
			t.Fatal(err)
		}
		in := ProvisionWorkflowInput{TenantID: row.ID, Slug: row.Slug}
		if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: false}, f.svc.JourneyAudit); err != nil {
			t.Fatal(err)
		}
		rows := cap.snapshot()
		if len(rows) != 1 {
			t.Fatalf("emitted %d rows, want exactly 1", len(rows))
		}
		// A-1 regression pin, failure leg — same literal prior-state pin.
		if from, _ := rows[0].outboxPayload["from_stage"].(string); from != "provisioning" {
			t.Errorf("settle from_stage = %q, want exactly \"provisioning\" (A-1 pin)", from)
		}
		assertStagePair(t, rows[0], "provisioning", "provisioning_failed", "tenant.provisioning_failed")
	})
}
