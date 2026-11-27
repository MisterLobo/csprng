package server

// Live-session trigger relay + consumer (TKT-207ab, ADR-052 D2 steps 2–3).
//
// This is the uniform sibling of provider_activated.go: a JetStream relay
// over the TKT-207aa booking-confirmed outbox and a durable NATS consumer
// that, per message, opens an F3-verified tenant context, records one
// durable async job keyed (tenant_id, booking_id) with a once-minted
// opaque session_id, and starts LiveSessionWorkflow by its deterministic
// id. It is registered from RunWithDeps beside the provider lane, reuses
// the open DB handle and loaded config, and closes from the same deferred
// teardown.
//
// Boundaries (this slice does NOT cross them):
//   - The workflow body, its sessions-table writes, timers and signals are
//     TKT-207z. This file only starts the workflow; it never writes a
//     session row and adds no signal type or mint predicate.
//   - The outbox row and its emit are TKT-207aa. This file only reads
//     committed rows and marks them processed after the PubAck.
//   - The authz/db seams are unchanged: F3 resolution, the search_path-first
//     rule and current_schema() verification are applied here, not
//     reimplemented.
//
// Boot posture (house criterion D): the hermetic mode injects a fake
// relay.NATSClient, a fake tenant scope and a fake workflow starter —
// `go test ./...` needs no DSN, no NATS and no Temporal. Production dials
// cfg.NATSURL, opens tenant handles from cfg.DatabaseURL and REFUSES TO
// BOOT on a nil DB handle, missing NATS/JetStream or a superuser/BYPASSRLS
// connecting role (db.CheckRLSVenue). Non-production warn-and-skips; rows
// stay unprocessed until a relay runs, so nothing is lost, only delayed.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/session"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// liveSessionStream is this lane's own JetStream stream. The PROVIDER
	// stream is never widened with these subjects.
	liveSessionStream = "LIVE_SESSION"
	// liveSessionConsumer is the durable consumer living in the Core
	// process (no separate Deployment, no new binary).
	liveSessionConsumer = "live-session-trigger-core"
	// liveSessionEventType is the TKT-207aa carrier's confirm event name
	// (booking.EventBookingConfirmed). It starts the workflow below.
	liveSessionEventType = "BookingConfirmed"
	// The TKT-207aa cancel event (booking.EventBookingCancelled) is carried
	// into the running workflow as the existing closed SessionEnded signal
	// (session.SignalSessionEnded) — ADR-051 D6 adds no fourth signal.
	// The event -> signal mapping itself is single-sourced in session.
	liveSessionCancelEventType = booking.EventBookingCancelled
	liveSessionCancelSignal    = session.SignalSessionEnded
	// liveSessionWorkflowType is the workflow type AND task queue pinned by
	// TKT-207z (mirroring booking.WorkflowTypeCreate = "BookingCreation").
	// The workflow body lands in TKT-207z; this lane only starts it.
	liveSessionWorkflowType = "LiveSession"

	liveSessionSubjectPrefix = "live.session."
	liveSessionTenantHeader  = "tenant_id"
	liveSessionEventHeader   = "event_type"
	liveSessionMsgIDHeader   = "Nats-Msg-Id"

	liveSessionMaxDeliver           = 3
	liveSessionAckWait              = 30 * time.Second
	liveSessionDefaultRelayInterval = 30 * time.Second
	liveSessionDefaultBatch         = 100
)

var liveSessionStreamSubjects = []string{"live.session.>"}

// errLiveSessionPoison marks messages that can never succeed (malformed
// payload, unparseable opaque ids). They are termed, never retried.
var errLiveSessionPoison = errors.New("live.session: poison message")

// liveSessionStreamConfig mirrors providersync.StreamConfig for this
// lane's own stream: explicit ack, bounded retention, dedup window.
func liveSessionStreamConfig() *nats.StreamConfig {
	return &nats.StreamConfig{
		Name:       liveSessionStream,
		Subjects:   liveSessionStreamSubjects,
		Storage:    nats.FileStorage,
		Retention:  nats.LimitsPolicy,
		MaxAge:     7 * 24 * time.Hour,
		MaxBytes:   5 * 1024 * 1024 * 1024,
		MaxMsgSize: 8 * 1024 * 1024,
		Discard:    nats.DiscardOld,
		Duplicates: 2 * time.Minute,
		Replicas:   1,
	}
}

func liveSessionConsumerConfig() *nats.ConsumerConfig {
	return &nats.ConsumerConfig{
		Durable:       liveSessionConsumer,
		Description:   "LiveSessionTrigger consumer (TKT-207ab)",
		AckPolicy:     nats.AckExplicitPolicy,
		MaxDeliver:    liveSessionMaxDeliver,
		AckWait:       liveSessionAckWait,
		DeliverPolicy: nats.DeliverAllPolicy,
		ReplayPolicy:  nats.ReplayInstantPolicy,
	}
}

func liveSessionSubject(tenantID string) string {
	return liveSessionSubjectPrefix + tenantID
}

// liveSessionNATSOptions mirrors the provider lane's dev-CA trust.
func liveSessionNATSOptions() []nats.Option {
	opts := []nats.Option{}
	ca := os.Getenv("NATS_TLS_CA")
	if ca == "" {
		ca = "infrastructure/certs/dev-ca.crt"
	}
	if _, err := os.Stat(ca); err == nil {
		opts = append(opts, nats.RootCAs(ca))
	}
	return opts
}

// liveSessionBookingPrefix is the only form of a booking id allowed in a
// log field: a prefix cannot identify a booking on its own. Full booking
// ids, session ids, bearer tokens and participant PII never reach the log.
func liveSessionBookingPrefix(id uuid.UUID) string {
	s := id.String()
	if len(s) < 8 {
		return "(not disclosed)"
	}
	return s[:8]
}

// ---------------------------------------------------------------------------
// Tenant context: the fixed, fail-closed sequence
// ---------------------------------------------------------------------------

// liveSessionContextTx is the narrow SQL surface of one tenant
// transaction. The production adapter issues the exact statements in the
// order below; tests inject a recorder to assert that order. No method
// here takes a caller-supplied tenant value.
type liveSessionContextTx interface {
	SetSearchPath(ctx context.Context, schema string) error
	SetCurrentTenant(ctx context.Context, tenantID uuid.UUID) error
	CurrentSchema(ctx context.Context) (string, error)
	Jobs() liveSessionJobStore
}

type bunLiveSessionContextTx struct{ tx bun.Tx }

func (t bunLiveSessionContextTx) SetSearchPath(ctx context.Context, schema string) error {
	// FIRST statement in the transaction, before any tenant query.
	_, err := t.tx.ExecContext(ctx, "SET LOCAL search_path TO "+quoteIdentSafe(schema))
	return err
}

func (t bunLiveSessionContextTx) SetCurrentTenant(ctx context.Context, tenantID uuid.UUID) error {
	_, err := t.tx.NewRaw("SELECT set_config('app.current_tenant', ?, true)", tenantID.String()).Exec(ctx)
	return err
}

func (t bunLiveSessionContextTx) CurrentSchema(ctx context.Context) (string, error) {
	var got string
	err := t.tx.NewRaw(`SELECT current_schema()`).Scan(ctx, &got)
	return got, err
}

func (t bunLiveSessionContextTx) Jobs() liveSessionJobStore {
	// Both adapters carry the same single bun.Tx field; a direct conversion
	// avoids the S1016 struct-literal copy and keeps one transaction handle.
	return bunLiveSessionJobStore(t)
}

// verifyLiveSessionTenantContext applies the fixed order shared by the
// start and cancel carriers:
//
//	(1) SET LOCAL search_path  (FIRST — no query may precede it)
//	(2) app.current_tenant
//	(3) current_schema() verified against the F3-resolved channel
//
// A zero channel, a GUC failure or a schema disagreement refuses before any
// job read or write: no session row, no public fallback.
func verifyLiveSessionTenantContext(ctx context.Context, tx liveSessionContextTx, ch authz.TenantChannel) error {
	if ch.IsZero() {
		return errors.New("live.session: zero tenant channel denied")
	}
	if err := tx.SetSearchPath(ctx, ch.Schema); err != nil {
		return fmt.Errorf("live.session: set search_path: %w", err)
	}
	if err := tx.SetCurrentTenant(ctx, ch.TenantID); err != nil {
		return fmt.Errorf("live.session: set current tenant: %w", err)
	}
	got, err := tx.CurrentSchema(ctx)
	if err != nil {
		return fmt.Errorf("live.session: verify current_schema: %w", err)
	}
	if got != ch.Schema {
		// No public fallback and no write: a mismatch is a tenant-confusion
		// attempt or a broken provisioning, never a reason to proceed.
		return errors.New("live.session: current_schema mismatch denied")
	}
	return nil
}

// runLiveSessionTenantContext is the confirm carrier: verify, then record
// the one durable job keyed (tenant_id, booking_id).
func runLiveSessionTenantContext(ctx context.Context, tx liveSessionContextTx, ch authz.TenantChannel, bookingID uuid.UUID) (uuid.UUID, string, error) {
	if err := verifyLiveSessionTenantContext(ctx, tx, ch); err != nil {
		return uuid.Nil, "", err
	}
	sessionID, workflowID, err := tx.Jobs().Record(ctx, ch.TenantID.String(), bookingID)
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("live.session: record job: %w", err)
	}
	return sessionID, workflowID, nil
}

// lookupLiveSessionJob is the cancel carrier's verified read: it resolves
// the already-recorded workflow id WITHOUT minting a session or starting a
// workflow. A cancel for a booking with no job is a no-op, never a new job.
func lookupLiveSessionJob(ctx context.Context, tx liveSessionContextTx, ch authz.TenantChannel, bookingID uuid.UUID) (uuid.UUID, string, bool, error) {
	if err := verifyLiveSessionTenantContext(ctx, tx, ch); err != nil {
		return uuid.Nil, "", false, err
	}
	sessionID, workflowID, found, err := tx.Jobs().Lookup(ctx, ch.TenantID.String(), bookingID)
	if err != nil {
		return uuid.Nil, "", false, fmt.Errorf("live.session: lookup job: %w", err)
	}
	return sessionID, workflowID, found, nil
}

// liveSessionJobStore records the durable job keyed (tenant_id,
// booking_id). Record returns the ALREADY-recorded session_id on
// redelivery; it never replaces it.
type liveSessionJobStore interface {
	Record(ctx context.Context, tenantID string, bookingID uuid.UUID) (sessionID uuid.UUID, workflowID string, err error)
	// Lookup reads the already-recorded job; a missing row is found=false,
	// never a minted id. The cancel carrier uses this half only.
	Lookup(ctx context.Context, tenantID string, bookingID uuid.UUID) (sessionID uuid.UUID, workflowID string, found bool, err error)
}

// bunLiveSessionJobStore implements Record with read-then-insert-on-conflict
// inside the verified tenant transaction. The id is minted only on the
// first insert; a losing concurrent insert re-reads the winner's row.
type bunLiveSessionJobStore struct{ tx bun.Tx }

func (s bunLiveSessionJobStore) recorded(ctx context.Context, tenantID string, bookingID uuid.UUID) (models.LiveSessionTriggerJob, error) {
	var job models.LiveSessionTriggerJob
	err := s.tx.NewSelect().
		Model(&job).
		Column("session_id", "workflow_id").
		Where("tenant_id = ?", tenantID).
		Where("booking_id = ?", bookingID).
		Scan(ctx)
	return job, err
}

func (s bunLiveSessionJobStore) Record(ctx context.Context, tenantID string, bookingID uuid.UUID) (uuid.UUID, string, error) {
	existing, err := s.recorded(ctx, tenantID, bookingID)
	if err == nil {
		return existing.SessionID, existing.WorkflowID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, "", err
	}

	// ADR-051 D4 / this ticket: a v4 uuid, minted once and recorded BEFORE
	// the workflow start so a redelivery cannot fork the workflow id.
	sessionID := uuid.New()
	workflowID := fmt.Sprintf("%s:session:lifecycle:%s", tenantID, sessionID)
	res, err := s.tx.NewInsert().
		Model(&models.LiveSessionTriggerJob{
			RoutingTenant: tenantID,
			BookingID:     bookingID,
			SessionID:     sessionID,
			WorkflowID:    workflowID,
		}).
		On("CONFLICT (tenant_id, booking_id) DO NOTHING").
		Exec(ctx)
	if err != nil {
		return uuid.Nil, "", err
	}
	if affected, err := res.RowsAffected(); err != nil {
		return uuid.Nil, "", err
	} else if affected == 1 {
		return sessionID, workflowID, nil
	}
	// A concurrent delivery won the insert race. Reuse its recorded id.
	winner, err := s.recorded(ctx, tenantID, bookingID)
	if err != nil {
		return uuid.Nil, "", err
	}
	return winner.SessionID, winner.WorkflowID, nil
}

func (s bunLiveSessionJobStore) Lookup(ctx context.Context, tenantID string, bookingID uuid.UUID) (uuid.UUID, string, bool, error) {
	job, err := s.recorded(ctx, tenantID, bookingID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, "", false, nil
	}
	if err != nil {
		return uuid.Nil, "", false, err
	}
	return job.SessionID, job.WorkflowID, true, nil
}

// liveSessionTenantScope owns one tenant handle per message. Run commits
// the tenant transaction only after the context sequence succeeds.
type liveSessionTenantScope interface {
	Run(ctx context.Context, ch authz.TenantChannel, bookingID uuid.UUID) (sessionID uuid.UUID, workflowID string, err error)
	// Lookup resolves the existing job for the cancel carrier without
	// recording one; a missing job is found=false.
	Lookup(ctx context.Context, ch authz.TenantChannel, bookingID uuid.UUID) (sessionID uuid.UUID, workflowID string, found bool, err error)
	Close() error
}

type bunLiveSessionTenantScope struct{ db *bun.DB }

func (s *bunLiveSessionTenantScope) Run(ctx context.Context, ch authz.TenantChannel, bookingID uuid.UUID) (uuid.UUID, string, error) {
	var sessionID uuid.UUID
	var workflowID string
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var runErr error
		sessionID, workflowID, runErr = runLiveSessionTenantContext(ctx, bunLiveSessionContextTx{tx: tx}, ch, bookingID)
		return runErr
	})
	if err != nil {
		return uuid.Nil, "", err
	}
	return sessionID, workflowID, nil
}

func (s *bunLiveSessionTenantScope) Lookup(ctx context.Context, ch authz.TenantChannel, bookingID uuid.UUID) (uuid.UUID, string, bool, error) {
	var sessionID uuid.UUID
	var workflowID string
	found := false
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var lookupErr error
		sessionID, workflowID, found, lookupErr = lookupLiveSessionJob(ctx, bunLiveSessionContextTx{tx: tx}, ch, bookingID)
		return lookupErr
	})
	if err != nil {
		return uuid.Nil, "", false, err
	}
	return sessionID, workflowID, found, nil
}

func (s *bunLiveSessionTenantScope) Close() error { return s.db.Close() }

// liveSessionDBFactory is the narrow handle-opening seam behind the
// production tenant scope. Production passes models.NewSchemaScopedDB;
// hermetic tests inject a fake bun handle over a fake database/sql driver
// so the REAL adapter chain (search_path → GUC → current_schema → job
// insert) is exercised with no live venue.
type liveSessionDBFactory func(dsn, schema string) (*bun.DB, error)

func openBunLiveSessionScopeWith(dsn string, open liveSessionDBFactory) func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) {
	return func(_ context.Context, ch authz.TenantChannel) (liveSessionTenantScope, error) {
		if ch.IsZero() {
			return nil, errors.New("live.session: refused to open a zero tenant channel")
		}
		if open == nil {
			return nil, errors.New("live.session: no tenant db factory wired")
		}
		tdb, err := open(dsn, ch.Schema)
		if err != nil {
			return nil, fmt.Errorf("live.session: open tenant schema handle: %w", err)
		}
		return &bunLiveSessionTenantScope{db: tdb}, nil
	}
}

func openBunLiveSessionScope(dsn string) func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) {
	return openBunLiveSessionScopeWith(dsn, models.NewSchemaScopedDB)
}

// liveSessionTriggerDepsForRun is the production wiring called from
// RunWithDeps beside startLiveSessionTrigger. It fills the real tenant
// scope opener from the ALREADY-LOADED cfg.DatabaseURL (the same seam
// provider_activated.go uses for tenant handles), so production messages
// reach the verified tenant context instead of the test-only fail-closed
// "no opener wired" branch. Hermetic tests call this builder too and can
// assert the opener is non-nil without a live venue.
func liveSessionTriggerDepsForRun(cfg *config.Config, tenantDir authz.TenantDirectory, inject liveSessionTriggerDeps) liveSessionTriggerDeps {
	if inject.tenantDir == nil {
		inject.tenantDir = tenantDir
	}
	if inject.openScope == nil && cfg != nil && cfg.DatabaseURL != "" {
		inject.openScope = openBunLiveSessionScope(cfg.DatabaseURL)
	}
	return inject
}

// ---------------------------------------------------------------------------
// Message processing and workflow start
// ---------------------------------------------------------------------------

// liveSessionPayload is the closed carrier shape. `participant_id` is an
// OPAQUE string all the way from Signal's `peer_id` to
// `session.LiveSessionSignal.ParticipantID`: it is never parsed as a uuid
// on the Core path (TKT-207ah AC12/AC13). The confirm/cancel carriers
// leave it empty; the presence branch is the only reader.
type liveSessionPayload struct {
	BookingID     string `json:"booking_id"`
	TenantID      string `json:"tenant_id"`
	ParticipantID string `json:"participant_id"`
}

// liveSessionTriggerDeps is the interface/config seam. Production fills
// only the parent-supplied values; hermetic tests replace the rest with
// fakes. There is deliberately no `if env == "dev"` branch in the logic.
type liveSessionTriggerDeps struct {
	publicDB    *bun.DB
	databaseURL string
	tenantDir   authz.TenantDirectory
	workflows   workflowStarter
	// signals is the same injected Temporal client's narrow signalling half.
	// Only the cancel carrier uses it; the confirm path still starts a
	// workflow through workflows. A nil signaller fails closed.
	signals booking.WorkflowSignaller
	// verifyPresenceParticipant is the narrow, tenant-scoped authoritative
	// booking read used by the presence forwarder. It returns true only on
	// a byte-exact match with ProviderID or ConsumerID; a nil verifier, a
	// read error or a non-match sends no signal. No uuid conversion of the
	// opaque id exists on this path.
	verifyPresenceParticipant func(ctx context.Context, tenantScope, sessionID, bookingID, participantID string) (bool, error)
	resolveTenant             func(context.Context, uuid.UUID) (authz.TenantChannel, error)
	openScope                 func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error)
	rlsCheck                  func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error)
	jsFactory                 func(relay.NATSClient) (nats.JetStreamContext, error)
	ensureStream              func(nats.JetStreamContext, *nats.StreamConfig) error
	runRelay                  func(context.Context, relay.NATSClient, liveSessionTriggerDeps)
	runConsumer               func(context.Context, nats.JetStreamContext, liveSessionTriggerDeps) error
	fatal                     func(string, ...zap.Field)
}

func resolveLiveSessionTenant(ctx context.Context, deps liveSessionTriggerDeps, tenantID string) (authz.TenantChannel, error) {
	id, err := uuid.Parse(strings.TrimSpace(tenantID))
	if err != nil {
		return authz.TenantChannel{}, fmt.Errorf("%w: invalid routing tenant", errLiveSessionPoison)
	}
	if deps.resolveTenant != nil {
		return deps.resolveTenant(ctx, id)
	}
	if deps.tenantDir == nil {
		return authz.TenantChannel{}, fmt.Errorf("live.session: no tenant directory wired: %w", authz.ErrEnrollmentUnavailable)
	}
	if byID, ok := deps.tenantDir.(authz.TenantIDDirectory); !ok || byID == nil {
		return authz.TenantChannel{}, fmt.Errorf("live.session: tenant directory cannot resolve an id: %w", authz.ErrEnrollmentUnavailable)
	}
	// F3 cross-check lives inside ResolveTenantChannelByID: the row's
	// schema_name must agree with ChannelSchemaName(row.Slug).
	return authz.ResolveTenantChannelByID(ctx, deps.tenantDir, id)
}

// signalLiveSessionEnded is the cancel carrier: the TKT-207aa cancel row
// reuses the closed SessionEnded signal on the ALREADY-RUNNING workflow. It
// never starts a workflow, mints a session id or writes a session row. A
// cancel without a recorded job is a no-op (there is nothing to end).
func signalLiveSessionEnded(ctx context.Context, deps liveSessionTriggerDeps, tenantID string, bookingID uuid.UUID, signalName string) error {
	if deps.signals == nil {
		return errors.New("live.session: no workflow signaller wired")
	}
	ch, err := resolveLiveSessionTenant(ctx, deps, tenantID)
	if err != nil {
		return fmt.Errorf("live.session: tenant context denied: %w", err)
	}
	if deps.openScope == nil {
		return errors.New("live.session: no tenant scope opener wired")
	}
	scope, err := deps.openScope(ctx, ch)
	if err != nil {
		return fmt.Errorf("live.session: open tenant scope: %w", err)
	}
	defer func() { _ = scope.Close() }()

	sessionID, workflowID, found, err := scope.Lookup(ctx, ch, bookingID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	// The closed payload carries only opaque references. No participant id
	// is invented by the consumer: the workflow re-reads the authoritative
	// booking row before it ends, so a forged payload cannot end a session.
	if err := deps.signals.SignalWorkflow(ctx, workflowID, "", signalName, session.LiveSessionSignal{
		TenantScope: ch.TenantID.String(), SessionID: sessionID.String(),
		BookingID: bookingID.String(),
	}); err != nil {
		return fmt.Errorf("live.session: SessionEnded signal: %w", err)
	}
	log.Info("server: live.session cancel signalled",
		zap.String("consumer", liveSessionConsumer),
		zap.String("tenant", ch.TenantID.String()),
		zap.String("booking_prefix", liveSessionBookingPrefix(bookingID)),
		zap.String("signal", signalName))
	return nil
}

// ---------------------------------------------------------------------------
// Presence forwarder (TKT-207ah)
// ---------------------------------------------------------------------------

// presenceGateKey is the process-local replay key: the tenant scope, the
// booking id (the only room identity Signal has) and the opaque participant
// id. No workflow id and no session id belong here.
type presenceGateKey struct {
	tenant      string
	booking     string
	participant string
}

// liveSessionPresenceGate is the second replay layer behind JetStream's
// bounded Nats-Msg-Id dedup window. It is process-local by design (Risk R1):
// a join is recorded only after a successful signal, a leave only once for
// a recorded join, and a replayed leave or leave-without-join changes
// nothing. The mutex is held across the signal so a concurrent duplicate
// cannot pass the check before the first signal commits.
var liveSessionPresenceGate = struct {
	mu      sync.Mutex
	present map[presenceGateKey]struct{}
}{present: make(map[presenceGateKey]struct{})}

// resetLiveSessionPresenceGate is test-only state hygiene; production never
// clears presence. The map is otherwise process-local and append-on-success.
func resetLiveSessionPresenceGate() {
	liveSessionPresenceGate.mu.Lock()
	defer liveSessionPresenceGate.mu.Unlock()
	liveSessionPresenceGate.present = make(map[presenceGateKey]struct{})
}

// presenceGateAccepts is called with the gate lock held. A join is accepted
// only for a previously unseen key; a leave only for a recorded join.
func presenceGateAccepts(eventType string, key presenceGateKey) bool {
	_, present := liveSessionPresenceGate.present[key]
	switch eventType {
	case session.EventSessionPresenceJoined:
		return !present
	case session.EventSessionPresenceLeft:
		return present
	default:
		return false
	}
}

// presenceGateCommit is called with the gate lock held, AFTER a successful
// SignalWorkflow; a failed signal leaves the gate untouched.
func presenceGateCommit(eventType string, key presenceGateKey) {
	switch eventType {
	case session.EventSessionPresenceJoined:
		liveSessionPresenceGate.present[key] = struct{}{}
	case session.EventSessionPresenceLeft:
		delete(liveSessionPresenceGate.present, key)
	}
}

// presenceVerifierFromService is the production verifier: one tenant-scoped
// authoritative read through the existing LoadBooking service, followed by
// a byte-exact string comparison with the row's opaque participant pair.
// There is deliberately no uuid.Parse on the participant id: both booking
// fields and the signal payload are strings (ADR-051 D6).
func presenceVerifierFromService(svc *session.LiveSessionService) func(context.Context, string, string, string, string) (bool, error) {
	return func(ctx context.Context, tenantScope, sessionID, bookingID, participantID string) (bool, error) {
		if svc == nil || participantID == "" {
			return false, errors.New("live.session: presence verifier unavailable")
		}
		row, err := svc.LoadBooking(ctx, session.LiveSessionStartInput{
			TenantID: tenantScope, BookingID: bookingID, SessionID: sessionID,
		})
		if err != nil {
			return false, fmt.Errorf("live.session: presence booking read: %w", err)
		}
		return row.ProviderID == participantID || row.ConsumerID == participantID, nil
	}
}

// signalLiveSessionPresence is the TKT-207ah forwarder: the same fixed
// tenant-context verification and recorded-job lookup as the cancel
// carrier, plus one authoritative participant re-verification, followed
// by an existing closed signal to the ALREADY-RUNNING workflow. It never
// starts a workflow, mints a session id or writes a session row. Every
// missing atom (signaller, verifier, tenant context, scope opener, job,
// participant match) refuses before any signal is sent.
func signalLiveSessionPresence(ctx context.Context, deps liveSessionTriggerDeps, tenantID string, bookingID uuid.UUID, participantID, eventType string) error {
	if deps.signals == nil {
		return errors.New("live.session: no workflow signaller wired")
	}
	if deps.verifyPresenceParticipant == nil {
		return errors.New("live.session: no presence participant verifier wired")
	}
	signalName, mapped := session.ReconciliationSignalForEvent(eventType)
	if !mapped || !session.IsPresenceEvent(eventType) {
		return errors.New("live.session: presence carrier is not mapped to the closed signal set")
	}
	if participantID == "" {
		return fmt.Errorf("%w: missing participant id", errLiveSessionPoison)
	}

	ch, err := resolveLiveSessionTenant(ctx, deps, tenantID)
	if err != nil {
		return fmt.Errorf("live.session: tenant context denied: %w", err)
	}
	if ch.IsZero() {
		return errors.New("live.session: zero tenant channel denied")
	}
	if deps.openScope == nil {
		return errors.New("live.session: no tenant scope opener wired")
	}
	scope, err := deps.openScope(ctx, ch)
	if err != nil {
		return fmt.Errorf("live.session: open tenant scope: %w", err)
	}
	defer func() { _ = scope.Close() }()

	sessionID, workflowID, found, err := scope.Lookup(ctx, ch, bookingID)
	if err != nil {
		return err
	}
	if !found {
		// A presence carrier arriving before the confirm job is a no-op:
		// there is no running workflow to signal (Risk R2).
		return nil
	}
	verified, err := deps.verifyPresenceParticipant(ctx, ch.TenantID.String(),
		sessionID.String(), bookingID.String(), participantID)
	if err != nil {
		return fmt.Errorf("live.session: presence participant verification: %w", err)
	}
	if !verified {
		return errors.New("live.session: presence participant refused")
	}

	key := presenceGateKey{ch.TenantID.String(), bookingID.String(), participantID}
	liveSessionPresenceGate.mu.Lock()
	defer liveSessionPresenceGate.mu.Unlock()
	if !presenceGateAccepts(eventType, key) {
		// A repeated join, replayed leave or leave without a join is
		// dropped before the signal; no state changes anywhere.
		return nil
	}
	if err := deps.signals.SignalWorkflow(ctx, workflowID, "", signalName, session.LiveSessionSignal{
		TenantScope: ch.TenantID.String(), SessionID: sessionID.String(),
		BookingID: bookingID.String(), ParticipantID: participantID,
	}); err != nil {
		return fmt.Errorf("live.session: %s signal: %w", signalName, err)
	}
	presenceGateCommit(eventType, key)
	log.Info("server: live.session presence signalled",
		zap.String("consumer", liveSessionConsumer),
		zap.String("tenant", ch.TenantID.String()),
		zap.String("booking_prefix", liveSessionBookingPrefix(bookingID)),
		zap.String("signal", signalName))
	return nil
}

// processLiveSessionPresenceMessage is the presence-specific sibling of
// processLiveSessionMessage: it carries the opaque participant id from the
// payload into the verified forwarder and leaves the confirm path's
// five-argument signature byte-identical.
func processLiveSessionPresenceMessage(ctx context.Context, deps liveSessionTriggerDeps, tenantID string, bookingID uuid.UUID, participantID, eventType string) error {
	if bookingID == uuid.Nil {
		return fmt.Errorf("%w: missing booking id", errLiveSessionPoison)
	}
	return signalLiveSessionPresence(ctx, deps, tenantID, bookingID, participantID, eventType)
}

// processLiveSessionMessage resolves the tenant, opens the verified
// context, records the job and starts the workflow; a cancel row instead
// signals the existing workflow. It writes no session row. Errors are
// returned to the caller for retry/dead-letter settlement.
func processLiveSessionMessage(ctx context.Context, deps liveSessionTriggerDeps, tenantID string, bookingID uuid.UUID, eventType string) error {
	switch eventType {
	case liveSessionCancelEventType:
		signalName, ok := session.ReconciliationSignalForEvent(eventType)
		if !ok || signalName != liveSessionCancelSignal {
			return errors.New("live.session: cancel carrier is not mapped to the closed signal set")
		}
		return signalLiveSessionEnded(ctx, deps, tenantID, bookingID, signalName)
	case "", liveSessionEventType:
		// The confirm path below is unchanged.
	default:
		// A future carrier event lands no job and no workflow.
		return nil
	}
	if bookingID == uuid.Nil {
		return fmt.Errorf("%w: missing booking id", errLiveSessionPoison)
	}
	ch, err := resolveLiveSessionTenant(ctx, deps, tenantID)
	if err != nil {
		return fmt.Errorf("live.session: tenant context denied: %w", err)
	}
	if deps.openScope == nil {
		return errors.New("live.session: no tenant scope opener wired")
	}
	scope, err := deps.openScope(ctx, ch)
	if err != nil {
		return fmt.Errorf("live.session: open tenant scope: %w", err)
	}
	defer func() { _ = scope.Close() }()

	sessionID, workflowID, err := scope.Run(ctx, ch, bookingID)
	if err != nil {
		return err
	}
	if deps.workflows == nil {
		return errors.New("live.session: no workflow starter wired")
	}
	if err := startLiveSessionWorkflow(ctx, deps.workflows, workflowID, ch.TenantID.String(), bookingID, sessionID); err != nil {
		return err
	}
	log.Info("server: live.session trigger recorded",
		zap.String("consumer", liveSessionConsumer),
		zap.String("tenant", ch.TenantID.String()),
		zap.String("booking_prefix", liveSessionBookingPrefix(bookingID)),
		zap.String("workflow_type", liveSessionWorkflowType))
	return nil
}

// liveSessionStartInput carries opaque ids only — no participant PII, no
// bearer token, no secret. TKT-207z owns the workflow that consumes it.
type liveSessionStartInput struct {
	TenantID  string `json:"tenant_id"`
	BookingID string `json:"booking_id"`
	SessionID string `json:"session_id"`
}

func startLiveSessionWorkflow(ctx context.Context, starter workflowStarter, workflowID, tenantID string, bookingID, sessionID uuid.UUID) error {
	_, err := starter.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        workflowID,
		TaskQueue: liveSessionWorkflowType,
	}, liveSessionWorkflowType, liveSessionStartInput{
		TenantID:  tenantID,
		BookingID: bookingID.String(),
		SessionID: sessionID.String(),
	})
	if isLiveSessionAlreadyStarted(err) {
		// A redelivery after a crash between start and ack is success; the
		// job already carries the one session_id embedded in this id.
		return nil
	}
	if err != nil {
		return fmt.Errorf("live.session: workflow start: %w", err)
	}
	return nil
}

// isLiveSessionAlreadyStarted mirrors provision.isNamespaceAlreadyExists:
// the SDK's typed error OR a raw gRPC AlreadyExists status. No other error
// is converted into a false success.
func isLiveSessionAlreadyStarted(err error) bool {
	if err == nil {
		return false
	}
	var exists *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &exists) {
		return true
	}
	return status.Code(err) == codes.AlreadyExists
}

// ---------------------------------------------------------------------------
// Relay: committed outbox rows → JetStream, mark only after PubAck
// ---------------------------------------------------------------------------

type liveSessionOutboxRow struct {
	ID        uuid.UUID
	BookingID uuid.UUID
	TenantID  string
	EventType string
	Payload   []byte
	Attempts  int32
}

type liveSessionOutboxStore interface {
	ListPending(ctx context.Context, limit int) ([]liveSessionOutboxRow, error)
	MarkProcessed(ctx context.Context, id uuid.UUID) error
	RecordFailure(ctx context.Context, id uuid.UUID, attempts int32, lastError string, deadLetter bool) error
}

type bunLiveSessionOutboxStore struct{ DB *bun.DB }

func (s bunLiveSessionOutboxStore) ListPending(ctx context.Context, limit int) ([]liveSessionOutboxRow, error) {
	rows := make([]liveSessionOutboxRow, 0)
	err := s.DB.NewSelect().
		Column("id", "booking_id", "tenant_id", "event_type", "payload", "attempts").
		Model((*models.BookingConfirmedOutbox)(nil)).
		Where("processed = false").
		Where("dead_letter = false").
		Order("created_at", "id").
		Limit(limit).
		Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s bunLiveSessionOutboxStore) MarkProcessed(ctx context.Context, id uuid.UUID) error {
	_, err := s.DB.NewUpdate().
		Model((*models.BookingConfirmedOutbox)(nil)).
		Set("processed = true").
		Set("processed_at = now()").
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (s bunLiveSessionOutboxStore) RecordFailure(ctx context.Context, id uuid.UUID, attempts int32, lastError string, deadLetter bool) error {
	q := s.DB.NewUpdate().
		Model((*models.BookingConfirmedOutbox)(nil)).
		Set("attempts = ?", attempts).
		Set("last_error = ?", lastError).
		Where("id = ?", id)
	if deadLetter {
		q = q.Set("dead_letter = true").
			Set("processed = true").
			Set("processed_at = now()")
	}
	_, err := q.Exec(ctx)
	return err
}

// liveSessionDiscoverTenants lists active tenant ids (the outbox's
// server-derived RoutingTenant key), not slugs: deriving a schema from a
// tenant id would address tenant_<uuid> (TKT-299).
func liveSessionDiscoverTenants(ctx context.Context, publicDB *bun.DB) ([]string, error) {
	if publicDB == nil {
		return nil, errors.New("live.session: no public database handle")
	}
	rows, err := publicDB.QueryContext(ctx,
		"SELECT id::text FROM public.tenants WHERE status = 'active' AND deleted_at IS NULL ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func publishLiveSessionRow(client relay.NATSClient, row liveSessionOutboxRow) error {
	if _, err := uuid.Parse(strings.TrimSpace(row.TenantID)); err != nil {
		return fmt.Errorf("%w: outbox row has an invalid routing tenant", errLiveSessionPoison)
	}
	payload := row.Payload
	if len(payload) == 0 {
		built, err := json.Marshal(liveSessionPayload{BookingID: row.BookingID.String(), TenantID: row.TenantID})
		if err != nil {
			return err
		}
		payload = built
	}
	msg := &nats.Msg{
		Subject: liveSessionSubject(row.TenantID),
		Data:    payload,
		Header: nats.Header{
			liveSessionMsgIDHeader:  {liveSessionEventType + ":" + row.BookingID.String()},
			liveSessionTenantHeader: {row.TenantID},
			liveSessionEventHeader:  {row.EventType},
		},
	}
	ack, err := client.PublishMsg(msg)
	if err != nil {
		return err
	}
	if ack != nil && ack.Duplicate {
		// Crash between publish and mark: dedup collapsed it; marking is
		// still correct. No full id in the log.
		log.Info("server: live.session duplicate publish collapsed",
			zap.String("consumer", liveSessionConsumer),
			zap.String("tenant", row.TenantID),
			zap.String("booking_prefix", liveSessionBookingPrefix(row.BookingID)))
	}
	return nil
}

func runLiveSessionRelay(ctx context.Context, client relay.NATSClient, deps liveSessionTriggerDeps) {
	interval := liveSessionDefaultRelayInterval
	if v := strings.TrimSpace(config.GetEnv("LIVE_SESSION_POLL_INTERVAL", "")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			interval = d
		}
	}
	openStore := func(tenantID string) (liveSessionOutboxStore, func(), error) {
		ch, err := resolveLiveSessionTenant(ctx, deps, tenantID)
		if err != nil {
			return nil, nil, err
		}
		tdb, err := models.NewSchemaScopedDB(deps.databaseURL, ch.Schema)
		if err != nil {
			return nil, nil, err
		}
		return bunLiveSessionOutboxStore{DB: tdb}, func() { _ = tdb.Close() }, nil
	}
	for {
		ids, err := liveSessionDiscoverTenants(ctx, deps.publicDB)
		if err != nil {
			log.Warn("server: live.session relay discovery failed", zap.Error(err))
		} else {
			for _, tenantID := range ids {
				store, cleanup, openErr := openStore(tenantID)
				if openErr != nil {
					log.Warn("server: live.session relay tenant store failed",
						zap.String("tenant", tenantID), zap.Error(openErr))
					continue
				}
				rows, listErr := store.ListPending(ctx, liveSessionDefaultBatch)
				if listErr == nil {
					for _, row := range rows {
						if pubErr := publishLiveSessionRow(client, row); pubErr != nil {
							_ = store.RecordFailure(ctx, row.ID, row.Attempts+1, pubErr.Error(), row.Attempts+1 >= liveSessionMaxDeliver)
							continue
						}
						_ = store.MarkProcessed(ctx, row.ID)
					}
				} else {
					log.Warn("server: live.session relay outbox read failed", zap.Error(listErr))
				}
				cleanup()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// ---------------------------------------------------------------------------
// Consumer: JetStream messages → processLiveSessionMessage, explicit settle
// ---------------------------------------------------------------------------

type liveSessionMessage interface {
	Data() []byte
	Header() nats.Header
	Ack() error
	Nak() error
	Term() error
	Metadata() (*nats.MsgMetadata, error)
}

type natsLiveSessionMessage struct{ m *nats.Msg }

func (m natsLiveSessionMessage) Data() []byte        { return m.m.Data }
func (m natsLiveSessionMessage) Header() nats.Header { return m.m.Header }
func (m natsLiveSessionMessage) Ack() error          { return m.m.Ack() }
func (m natsLiveSessionMessage) Nak() error          { return m.m.Nak() }
func (m natsLiveSessionMessage) Term() error         { return m.m.Term() }
func (m natsLiveSessionMessage) Metadata() (*nats.MsgMetadata, error) {
	return m.m.Metadata()
}

func settleLiveSessionMessage(msg liveSessionMessage, err error) error {
	if err == nil {
		return msg.Ack()
	}
	if errors.Is(err, errLiveSessionPoison) {
		return msg.Term()
	}
	delivered := 1
	if md, mdErr := msg.Metadata(); mdErr == nil && md != nil && md.NumDelivered > 0 {
		delivered = int(md.NumDelivered)
	}
	if delivered >= liveSessionMaxDeliver {
		return msg.Term()
	}
	return msg.Nak()
}

func consumeLiveSessionMessage(ctx context.Context, deps liveSessionTriggerDeps, msg liveSessionMessage) error {
	var payload liveSessionPayload
	if err := json.Unmarshal(msg.Data(), &payload); err != nil {
		return settleLiveSessionMessage(msg, fmt.Errorf("%w: malformed payload", errLiveSessionPoison))
	}
	tenantID := strings.TrimSpace(payload.TenantID)
	if tenantID == "" {
		tenantID = msg.Header().Get(liveSessionTenantHeader)
	}
	bookingID, err := uuid.Parse(strings.TrimSpace(payload.BookingID))
	if err != nil {
		return settleLiveSessionMessage(msg, fmt.Errorf("%w: invalid booking id", errLiveSessionPoison))
	}
	eventType := msg.Header().Get(liveSessionEventHeader)
	if session.IsPresenceEvent(eventType) {
		// The participant id stays an opaque string end-to-end: no
		// uuid.Parse is applied to it (the only parse above is the
		// pre-existing booking id parse).
		return settleLiveSessionMessage(msg,
			processLiveSessionPresenceMessage(ctx, deps, tenantID, bookingID, payload.ParticipantID, eventType))
	}
	return settleLiveSessionMessage(msg,
		processLiveSessionMessage(ctx, deps, tenantID, bookingID, eventType))
}

type liveSessionPullSubscription interface {
	Fetch(batch int, opts ...nats.PullOpt) ([]*nats.Msg, error)
	Drain() error
}

func runLiveSessionPullLoop(ctx context.Context, sub liveSessionPullSubscription, handle func(*nats.Msg)) error {
	for {
		select {
		case <-ctx.Done():
			if err := sub.Drain(); err != nil {
				log.Warn("server: live.session consumer drain failed", zap.Error(err))
			}
			return nil
		default:
		}
		msgs, err := sub.Fetch(1, nats.MaxWait(time.Second))
		if err != nil {
			if errors.Is(err, nats.ErrTimeout) {
				continue
			}
			return fmt.Errorf("live.session: fetch consumer %q: %w", liveSessionConsumer, err)
		}
		for _, m := range msgs {
			handle(m)
		}
	}
}

func runLiveSessionConsumer(ctx context.Context, js nats.JetStreamContext, deps liveSessionTriggerDeps) error {
	if js == nil {
		return errors.New("live.session: jetstream context is nil")
	}
	cfg := liveSessionConsumerConfig()
	if _, err := js.AddConsumer(liveSessionStream, cfg); err != nil {
		if _, updateErr := js.UpdateConsumer(liveSessionStream, cfg); updateErr != nil {
			return fmt.Errorf("live.session: ensure consumer %q: %w", liveSessionConsumer, updateErr)
		}
	}
	sub, err := js.PullSubscribe(liveSessionStreamSubjects[0], liveSessionConsumer, nats.BindStream(liveSessionStream))
	if err != nil {
		return fmt.Errorf("live.session: subscribe %q: %w", liveSessionConsumer, err)
	}
	return runLiveSessionPullLoop(ctx, sub, func(m *nats.Msg) {
		if err := consumeLiveSessionMessage(ctx, deps, natsLiveSessionMessage{m: m}); err != nil {
			log.Warn("server: live.session message settle failed", zap.Error(err))
		}
	})
}

// ---------------------------------------------------------------------------
// Boot posture and wiring
// ---------------------------------------------------------------------------

// liveSessionBootReason is the single fail-closed verdict. An empty
// string means the lane may start; production treats a non-empty verdict
// as a boot refusal and every other venue warn-and-skips. The reason is a
// CLASS, never a role name, id, token or other identifier.
// The dev-only opt-in CSPRNG_LIVE_SESSION_RELAXED_VENUE=1 skips only the
// venue measurement in non-production venues; in production the same
// flag yields a refusal reason that the unchanged boot closure turns
// FATAL (TKT-408).
func liveSessionBootReason(ctx context.Context, publicDB *bun.DB, natsURL string, check func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error), production bool) string {
	if publicDB == nil {
		return "no database handle"
	}
	if strings.TrimSpace(natsURL) == "" {
		return "no NATS URL configured"
	}
	// The flag is read through the config seam only (default empty), and
	// only the exact value "1" is an opt-in. Universal guards above run
	// first in every venue, regardless of this value.
	relaxedVenue := config.GetEnv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "") == "1"
	if relaxedVenue {
		if production {
			return "relaxed venue opt-in refused in production"
		}
		return ""
	}
	if check == nil {
		check = db.CheckRLSVenue
	}
	venue, err := check(ctx, publicDB)
	if err != nil {
		if errors.Is(err, db.ErrRLSVenueUnqualified) {
			return "RLS venue unqualified"
		}
		return "RLS venue could not be measured"
	}
	if venue.Superuser {
		return "connecting role is superuser"
	}
	if venue.BypassRLS {
		return "connecting role has BYPASSRLS"
	}
	return ""
}

func liveSessionFatal(deps liveSessionTriggerDeps, msg string, fields ...zap.Field) {
	if deps.fatal != nil {
		deps.fatal(msg, fields...)
		return
	}
	log.Fatal(msg, fields...)
}

// startLiveSessionTrigger mirrors startProviderActivated: relay + consumer
// goroutines, a stop func that closes the NATS connection, and a start log
// in the `server:` family. client is the injectable relay.NATSClient seam;
// deps carries the other hermetic seams. Production calls it with a nil
// client so the real connection is dialed from cfg.NATSURL.
func startLiveSessionTrigger(ctx context.Context, cfg *config.Config, publicDB *bun.DB, workflows workflowStarter, client relay.NATSClient, deps liveSessionTriggerDeps) func() {
	noop := func() {}
	production := cfg != nil && isProductionEnvironment(cfg.Env)
	natsURL := ""
	if cfg != nil {
		natsURL = cfg.NATSURL
		deps.databaseURL = cfg.DatabaseURL
	}
	deps.publicDB = publicDB
	deps.workflows = workflows
	if deps.signals == nil {
		// The same injected Temporal client serves both halves: start on
		// confirm, signal on cancel. No new client or signal type is added.
		if signaller, ok := workflows.(booking.WorkflowSignaller); ok {
			deps.signals = signaller
		}
	}
	refuse := func(reason string) func() {
		fields := []zap.Field{zap.String("reason", reason)}
		if production {
			liveSessionFatal(deps, "server: live.session boot refused", fields...)
			return noop
		}
		log.Warn("server: live.session relay/consumer skipped", fields...)
		return noop
	}

	if reason := liveSessionBootReason(ctx, publicDB, natsURL, deps.rlsCheck, production); reason != "" {
		return refuse(reason)
	}
	if client == nil {
		dialed, err := relay.NewNATSClient(natsURL, liveSessionNATSOptions()...)
		if err != nil {
			return refuse("NATS unreachable")
		}
		client = dialed
	}
	if deps.jsFactory == nil {
		deps.jsFactory = func(c relay.NATSClient) (nats.JetStreamContext, error) { return c.JetStream() }
	}
	js, err := deps.jsFactory(client)
	if err != nil {
		client.Close()
		return refuse("JetStream unavailable")
	}
	if deps.ensureStream == nil {
		deps.ensureStream = relay.EnsureStream
	}
	if err := deps.ensureStream(js, liveSessionStreamConfig()); err != nil {
		client.Close()
		return refuse("stream ensure failed")
	}
	if deps.runRelay == nil {
		deps.runRelay = runLiveSessionRelay
	}
	if deps.runConsumer == nil {
		deps.runConsumer = runLiveSessionConsumer
	}

	log.Info("server: live.session relay+consumer starting",
		zap.String("consumer", liveSessionConsumer),
		zap.String("stream", liveSessionStream))
	go deps.runRelay(ctx, client, deps)
	go func() {
		if err := deps.runConsumer(ctx, js, deps); err != nil {
			log.Warn("server: live.session consumer stopped", zap.Error(err))
		}
	}()
	return func() { client.Close() }
}
