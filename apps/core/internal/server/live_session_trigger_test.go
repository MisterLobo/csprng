package server

// TKT-207ab — hermetic tests for the live-session trigger relay/consumer.
// No DSN, no NATS, no Temporal: every dependency is a fake behind the
// relay.NATSClient / tenant-scope / workflow-starter seams.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/session"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// --- fakes -----------------------------------------------------------------

type fakeLiveSessionJobStore struct {
	sessionID  uuid.UUID
	workflowID string
	err        error
	recorded   int
	found      bool
}

func (f *fakeLiveSessionJobStore) Record(_ context.Context, _ string, _ uuid.UUID) (uuid.UUID, string, error) {
	f.recorded++
	return f.sessionID, f.workflowID, f.err
}

func (f *fakeLiveSessionJobStore) Lookup(_ context.Context, _ string, _ uuid.UUID) (uuid.UUID, string, bool, error) {
	return f.sessionID, f.workflowID, f.found, f.err
}

type fakeLiveSessionContextTx struct {
	ops        []string
	current    string
	currentErr error
	jobs       liveSessionJobStore
}

func (f *fakeLiveSessionContextTx) SetSearchPath(_ context.Context, schema string) error {
	f.ops = append(f.ops, "search_path:"+schema)
	return nil
}
func (f *fakeLiveSessionContextTx) SetCurrentTenant(_ context.Context, id uuid.UUID) error {
	f.ops = append(f.ops, "current_tenant:"+id.String())
	return nil
}
func (f *fakeLiveSessionContextTx) CurrentSchema(context.Context) (string, error) {
	f.ops = append(f.ops, "current_schema")
	return f.current, f.currentErr
}
func (f *fakeLiveSessionContextTx) Jobs() liveSessionJobStore {
	f.ops = append(f.ops, "jobs")
	return f.jobs
}

type fakeLiveSessionJob struct {
	tenantID   string
	bookingID  uuid.UUID
	sessionID  uuid.UUID
	workflowID string
}

type fakeLiveSessionScope struct {
	jobs       map[string]fakeLiveSessionJob
	mints      int
	runs       int
	lookups    int
	closes     int
	fixedID    uuid.UUID
	fixedModel bool
}

func (f *fakeLiveSessionScope) Run(_ context.Context, ch authz.TenantChannel, bookingID uuid.UUID) (uuid.UUID, string, error) {
	f.runs++
	key := ch.TenantID.String() + ":" + bookingID.String()
	if rec, ok := f.jobs[key]; ok {
		return rec.sessionID, rec.workflowID, nil
	}
	sessionID := uuid.New()
	if f.fixedModel {
		sessionID = f.fixedID
	}
	f.mints++
	workflowID := fmt.Sprintf("%s:session:lifecycle:%s", ch.TenantID.String(), sessionID)
	f.jobs[key] = fakeLiveSessionJob{ch.TenantID.String(), bookingID, sessionID, workflowID}
	return sessionID, workflowID, nil
}
func (f *fakeLiveSessionScope) Lookup(_ context.Context, ch authz.TenantChannel, bookingID uuid.UUID) (uuid.UUID, string, bool, error) {
	f.lookups++
	key := ch.TenantID.String() + ":" + bookingID.String()
	if rec, ok := f.jobs[key]; ok {
		return rec.sessionID, rec.workflowID, true, nil
	}
	return uuid.Nil, "", false, nil
}
func (f *fakeLiveSessionScope) Close() error { f.closes++; return nil }

type fakeLiveSessionRun struct{}

func (fakeLiveSessionRun) Get(context.Context, any) error { return nil }
func (fakeLiveSessionRun) GetID() string                  { return "" }

type fakeLiveSessionSignal struct {
	workflowID string
	runID      string
	name       string
	arg        any
}

type fakeLiveSessionStarter struct {
	options   []client.StartWorkflowOptions
	workflows []any
	signals   []fakeLiveSessionSignal
	err       error
}

func (f *fakeLiveSessionStarter) ExecuteWorkflow(_ context.Context, opts client.StartWorkflowOptions, workflow any, _ ...any) (workflowRun, error) {
	f.options = append(f.options, opts)
	f.workflows = append(f.workflows, workflow)
	if f.err != nil {
		return nil, f.err
	}
	return fakeLiveSessionRun{}, nil
}

func (f *fakeLiveSessionStarter) SignalWorkflow(_ context.Context, workflowID, runID, name string, arg any) error {
	f.signals = append(f.signals, fakeLiveSessionSignal{workflowID, runID, name, arg})
	return nil
}

type fakeLiveSessionNATS struct {
	closes    int
	jsErr     error
	published []*nats.Msg
}

func (f *fakeLiveSessionNATS) JetStream(...nats.JSOpt) (nats.JetStreamContext, error) {
	return nil, f.jsErr
}
func (f *fakeLiveSessionNATS) PublishMsg(m *nats.Msg, _ ...nats.PubOpt) (*nats.PubAck, error) {
	f.published = append(f.published, m)
	return nil, nil
}
func (f *fakeLiveSessionNATS) Conn() *nats.Conn { return nil }
func (f *fakeLiveSessionNATS) Close()           { f.closes++ }

func fakeLiveSessionDeps(tenantID uuid.UUID, scope liveSessionTenantScope, starter *fakeLiveSessionStarter) liveSessionTriggerDeps {
	ch := authz.TenantChannel{Slug: "acme", TenantID: tenantID, Schema: "tenant_acme"}
	return liveSessionTriggerDeps{
		resolveTenant: func(context.Context, uuid.UUID) (authz.TenantChannel, error) { return ch, nil },
		openScope:     func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) { return scope, nil },
		workflows:     starter,
		signals:       starter,
	}
}

func fakeLiveSessionVenue(_ context.Context, _ db.RLSVenueQuerier) (db.RLSVenue, error) {
	return db.RLSVenue{}, nil
}

func captureLiveSessionLogs(t *testing.T) (*observer.ObservedLogs, func()) {
	t.Helper()
	core, logs := observer.New(zap.DebugLevel)
	prev := log
	log = zap.New(core)
	return logs, func() { log = prev }
}

// withLiveSessionLogger installs the package's zap observer seam for
// tests that reach a log.Info/log.Warn path. The package logger is nil
// until RunWithDeps wires it, so hermetic tests must supply one.
func withLiveSessionLogger(t *testing.T) func() {
	t.Helper()
	_, restore := captureLiveSessionLogs(t)
	return restore
}

// --- named tests -----------------------------------------------------------

func TestLiveSessionTriggerTenantContext(t *testing.T) {
	tenantID := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	bookingID := uuid.MustParse("22222222-3333-4444-8555-666666666666")
	sessionID := uuid.MustParse("33333333-4444-4555-8666-777777777777")
	ch := authz.TenantChannel{Slug: "acme", TenantID: tenantID, Schema: "tenant_acme"}

	// F3 resolution: the row's own schema agrees with ChannelSchemaName.
	dir := authz.NewInMemoryTenantDirectory()
	dir.SeedTenant("acme", tenantID, true)
	resolved, err := authz.ResolveTenantChannelByID(context.Background(), dir, tenantID)
	if err != nil || resolved.Schema != ch.Schema || resolved.TenantID != tenantID {
		t.Fatalf("F3 resolve = %+v, %v", resolved, err)
	}

	// Fixed order: search_path FIRST, then tenant GUC, then current_schema,
	// then the single job write.
	jobs := &fakeLiveSessionJobStore{sessionID: sessionID, workflowID: fmt.Sprintf("%s:session:lifecycle:%s", tenantID, sessionID)}
	tx := &fakeLiveSessionContextTx{jobs: jobs, current: ch.Schema}
	gotID, gotWorkflow, err := runLiveSessionTenantContext(context.Background(), tx, ch, bookingID)
	if err != nil {
		t.Fatalf("context sequence: %v", err)
	}
	wantOps := []string{
		"search_path:" + ch.Schema,
		"current_tenant:" + tenantID.String(),
		"current_schema",
		"jobs",
	}
	if strings.Join(tx.ops, "|") != strings.Join(wantOps, "|") {
		t.Fatalf("statement order = %v, want %v", tx.ops, wantOps)
	}
	if gotID != sessionID || gotWorkflow != jobs.workflowID || jobs.recorded != 1 {
		t.Fatalf("recorded job = %s/%s (calls %d)", gotID, gotWorkflow, jobs.recorded)
	}

	// current_schema() disagreeing with the resolved channel denies BEFORE
	// the job write — no public fallback.
	bad := &fakeLiveSessionContextTx{jobs: jobs, current: "public"}
	if _, _, err := runLiveSessionTenantContext(context.Background(), bad, ch, bookingID); err == nil {
		t.Fatal("current_schema mismatch was not denied")
	}
	if bad.ops[len(bad.ops)-1] == "jobs" {
		t.Fatal("job was recorded despite a current_schema mismatch")
	}

	// A zero channel is denied before any statement.
	zero := &fakeLiveSessionContextTx{jobs: jobs, current: ch.Schema}
	if _, _, err := runLiveSessionTenantContext(context.Background(), zero, authz.TenantChannel{}, bookingID); err == nil {
		t.Fatal("zero tenant channel was not denied")
	}
	if len(zero.ops) != 0 {
		t.Fatalf("statements ran on a zero channel: %v", zero.ops)
	}

	// F3 mismatch: no scope is opened, so no write anywhere.
	wrongDir := authz.NewInMemoryTenantDirectory()
	wrongDir.SeedTenantRow("acme", tenantID, true, "tenant_wrong")
	opened := 0
	deps := liveSessionTriggerDeps{
		tenantDir: wrongDir,
		openScope: func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) {
			opened++
			return &fakeLiveSessionScope{jobs: map[string]fakeLiveSessionJob{}}, nil
		},
	}
	if err := processLiveSessionMessage(context.Background(), deps, tenantID.String(), bookingID, liveSessionEventType); err == nil {
		t.Fatal("F3 schema mismatch was not denied")
	}
	if opened != 0 {
		t.Fatalf("tenant scope opened %d time(s) on a denied context", opened)
	}
}

func TestLiveSessionTriggerIdempotentStart(t *testing.T) {
	defer withLiveSessionLogger(t)()
	tenantID := uuid.MustParse("44444444-5555-4666-8777-888888888888")
	bookingID := uuid.MustParse("55555555-6666-4777-8888-999999999999")
	scope := &fakeLiveSessionScope{jobs: map[string]fakeLiveSessionJob{}}
	starter := &fakeLiveSessionStarter{}
	deps := fakeLiveSessionDeps(tenantID, scope, starter)
	ctx := context.Background()

	if err := processLiveSessionMessage(ctx, deps, tenantID.String(), bookingID, liveSessionEventType); err != nil {
		t.Fatalf("first delivery: %v", err)
	}
	if scope.mints != 1 || len(starter.options) != 1 || scope.closes != 1 {
		t.Fatalf("first delivery: mints=%d starts=%d closes=%d", scope.mints, len(starter.options), scope.closes)
	}
	firstID := starter.options[0].ID
	if want := fmt.Sprintf("%s:session:lifecycle:", tenantID.String()); !strings.HasPrefix(firstID, want) {
		t.Fatalf("workflow id %q does not start with %q", firstID, want)
	}
	if starter.options[0].TaskQueue != liveSessionWorkflowType || starter.workflows[0] != liveSessionWorkflowType {
		t.Fatalf("start target = %+v / %v", starter.options[0], starter.workflows[0])
	}

	// Redelivery reuses the recorded id; AlreadyStarted is success.
	starter.err = &serviceerror.WorkflowExecutionAlreadyStarted{Message: "already running"}
	if err := processLiveSessionMessage(ctx, deps, tenantID.String(), bookingID, liveSessionEventType); err != nil {
		t.Fatalf("AlreadyStarted redelivery: %v", err)
	}
	if scope.mints != 1 || len(starter.options) != 2 || starter.options[1].ID != firstID {
		t.Fatalf("redelivery forked the id: mints=%d ids=%v", scope.mints, starter.options)
	}

	// A raw gRPC AlreadyExists is the same idempotent success.
	starter.err = status.Error(codes.AlreadyExists, "duplicate")
	if err := processLiveSessionMessage(ctx, deps, tenantID.String(), bookingID, liveSessionEventType); err != nil {
		t.Fatalf("AlreadyExists redelivery: %v", err)
	}
	if scope.mints != 1 {
		t.Fatalf("mint count drifted to %d", scope.mints)
	}

	// Any other start error is a retry signal, never a false success.
	starter.err = status.Error(codes.Internal, "temporal unavailable")
	if err := processLiveSessionMessage(ctx, deps, tenantID.String(), bookingID, liveSessionEventType); err == nil {
		t.Fatal("non-AlreadyExists start error was swallowed")
	}
	if scope.mints != 1 {
		t.Fatalf("failed start minted another id: %d", scope.mints)
	}
}

// TKT-207ac AC15 — the booking cancel carrier signals the ALREADY-RUNNING
// workflow with the existing closed SessionEnded signal. No new job, no
// workflow start, no session row and no fourth signal.
func TestLiveSessionTriggerCancelledEventSignalsEnd(t *testing.T) {
	defer withLiveSessionLogger(t)()
	tenantID := uuid.MustParse("aaaaaaaa-1111-4bbb-8ccc-dddddddddddd")
	bookingID := uuid.MustParse("bbbbbbbb-2222-4ccc-8ddd-eeeeeeeeeeee")
	sessionID := uuid.MustParse("cccccccc-3333-4ddd-8eee-ffffffffffff")
	workflowID := fmt.Sprintf("%s:session:lifecycle:%s", tenantID.String(), sessionID)
	scope := &fakeLiveSessionScope{jobs: map[string]fakeLiveSessionJob{
		tenantID.String() + ":" + bookingID.String(): {tenantID.String(), bookingID, sessionID, workflowID},
	}}
	starter := &fakeLiveSessionStarter{}
	deps := fakeLiveSessionDeps(tenantID, scope, starter)
	ctx := context.Background()

	if err := processLiveSessionMessage(ctx, deps, tenantID.String(), bookingID, booking.EventBookingCancelled); err != nil {
		t.Fatalf("cancel carrier: %v", err)
	}
	if len(starter.options) != 0 || scope.mints != 0 || scope.runs != 0 {
		t.Fatalf("cancel started a workflow or minted a job: starts=%d mints=%d runs=%d",
			len(starter.options), scope.mints, scope.runs)
	}
	if len(starter.signals) != 1 {
		t.Fatalf("cancel signalled %d time(s), want 1", len(starter.signals))
	}
	got := starter.signals[0]
	if got.workflowID != workflowID || got.name != session.SignalSessionEnded || got.runID != "" {
		t.Fatalf("signal = %+v, want %q / %q", got, workflowID, session.SignalSessionEnded)
	}
	payload, ok := got.arg.(session.LiveSessionSignal)
	if !ok || payload.TenantScope != tenantID.String() || payload.SessionID != sessionID.String() ||
		payload.BookingID != bookingID.String() || payload.ParticipantID != "" {
		t.Fatalf("closed signal payload = %+v (type ok=%v)", payload, ok)
	}

	// A cancel for a booking with no recorded job is a no-op: no minted
	// session, no signal to a workflow that does not exist.
	unknown := uuid.MustParse("dddddddd-4444-4eee-8fff-000000000000")
	if err := processLiveSessionMessage(ctx, deps, tenantID.String(), unknown, booking.EventBookingCancelled); err != nil {
		t.Fatalf("cancel with no job: %v", err)
	}
	if len(starter.signals) != 1 || scope.mints != 0 {
		t.Fatalf("unknown cancel minted or signalled: signals=%d mints=%d", len(starter.signals), scope.mints)
	}
}

func TestLiveSessionTriggerProductionBootFailClosed(t *testing.T) {
	defer withLiveSessionLogger(t)()
	client := &fakeLiveSessionNATS{}
	cfg := &config.Config{Env: "prod", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	started := make(chan struct{}, 4)
	deps := liveSessionTriggerDeps{
		rlsCheck:     fakeLiveSessionVenue,
		fatal:        func(string, ...zap.Field) {},
		jsFactory:    func(relay.NATSClient) (nats.JetStreamContext, error) { return nil, nil },
		ensureStream: func(nats.JetStreamContext, *nats.StreamConfig) error { return nil },
		runRelay:     func(context.Context, relay.NATSClient, liveSessionTriggerDeps) {},
		runConsumer: func(ctx context.Context, _ nats.JetStreamContext, _ liveSessionTriggerDeps) error {
			started <- struct{}{}
			<-ctx.Done()
			return nil
		},
	}

	fatals := 0
	deps.fatal = func(string, ...zap.Field) { fatals++ }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Nil DB refuses boot.
	if stop := startLiveSessionTrigger(ctx, cfg, nil, nil, client, deps); stop == nil {
		t.Fatal("nil stop func on refusal")
	}
	// Missing NATS refuses boot.
	noNATS := *cfg
	noNATS.NATSURL = ""
	startLiveSessionTrigger(ctx, &noNATS, new(bun.DB), nil, client, deps)
	// Unmeasurable RLS venue refuses boot.
	unmeasured := deps
	unmeasured.rlsCheck = func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
		return db.RLSVenue{}, fmt.Errorf("catalog unavailable")
	}
	startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, client, unmeasured)

	if fatals != 3 {
		t.Fatalf("production boot fatals = %d, want 3", fatals)
	}
	if client.closes != 0 {
		t.Fatalf("refused boot closed the NATS client %d time(s)", client.closes)
	}
	select {
	case <-started:
		t.Fatal("refused boot started a consumer")
	default:
	}

	// A qualified venue boots and a stop func closes the client.
	stop := startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, client, deps)
	if stop == nil {
		t.Fatal("qualified production boot returned nil stop")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("consumer goroutine did not start")
	}
	stop()
	if client.closes != 1 {
		t.Fatalf("stop closed the NATS client %d time(s), want 1", client.closes)
	}
}

func TestLiveSessionTriggerRejectsBypassRLS(t *testing.T) {
	defer withLiveSessionLogger(t)()
	ctx := context.Background()
	if reason := liveSessionBootReason(ctx, new(bun.DB), "nats://fake:4222",
		func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
			return db.RLSVenue{BypassRLS: true}, nil
		}, true); !strings.Contains(reason, "BYPASSRLS") {
		t.Fatalf("BYPASSRLS verdict = %q", reason)
	}
	if reason := liveSessionBootReason(ctx, new(bun.DB), "nats://fake:4222",
		func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
			return db.RLSVenue{Superuser: true}, nil
		}, true); !strings.Contains(reason, "superuser") {
		t.Fatalf("superuser verdict = %q", reason)
	}
	if reason := liveSessionBootReason(ctx, new(bun.DB), "nats://fake:4222", fakeLiveSessionVenue, true); reason != "" {
		t.Fatalf("qualified venue verdict = %q, want empty", reason)
	}

	// The production call site itself refuses a BYPASSRLS role.
	client := &fakeLiveSessionNATS{}
	fatals := 0
	started := make(chan struct{}, 1)
	deps := liveSessionTriggerDeps{
		rlsCheck: func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
			return db.RLSVenue{BypassRLS: true}, nil
		},
		fatal:        func(string, ...zap.Field) { fatals++ },
		jsFactory:    func(relay.NATSClient) (nats.JetStreamContext, error) { return nil, nil },
		ensureStream: func(nats.JetStreamContext, *nats.StreamConfig) error { return nil },
		runRelay:     func(context.Context, relay.NATSClient, liveSessionTriggerDeps) {},
		runConsumer: func(ctx context.Context, _ nats.JetStreamContext, _ liveSessionTriggerDeps) error {
			started <- struct{}{}
			<-ctx.Done()
			return nil
		},
	}
	cfg := &config.Config{Env: "production", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	start := startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, client, deps)
	if fatals != 1 {
		t.Fatalf("BYPASSRLS boot fatals = %d, want 1", fatals)
	}
	select {
	case <-started:
		t.Fatal("BYPASSRLS role started a consumer")
	default:
	}
	if client.closes != 0 || start == nil {
		t.Fatalf("refusal: closes=%d stopNil=%v", client.closes, start == nil)
	}
}

func TestLiveSessionTriggerTeardownClosesConsumer(t *testing.T) {
	defer withLiveSessionLogger(t)()
	ctx, cancel := context.WithCancel(context.Background())
	client := &fakeLiveSessionNATS{}
	started := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)
	cfg := &config.Config{Env: "dev", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	deps := liveSessionTriggerDeps{
		rlsCheck:     fakeLiveSessionVenue,
		jsFactory:    func(relay.NATSClient) (nats.JetStreamContext, error) { return nil, nil },
		ensureStream: func(nats.JetStreamContext, *nats.StreamConfig) error { return nil },
		runRelay:     func(context.Context, relay.NATSClient, liveSessionTriggerDeps) {},
		runConsumer: func(ctx context.Context, _ nats.JetStreamContext, _ liveSessionTriggerDeps) error {
			started <- struct{}{}
			<-ctx.Done()
			cancelled <- struct{}{}
			return nil
		},
	}

	stop := startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, client, deps)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("consumer did not start")
	}
	cancel()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("consumer did not observe cancellation")
	}
	stop()
	if client.closes != 1 {
		t.Fatalf("teardown closed the consumer connection %d time(s), want 1", client.closes)
	}
}

func TestLiveSessionTriggerLogsNoFullIdentifiers(t *testing.T) {
	logs, restore := captureLiveSessionLogs(t)
	defer restore()

	tenantID := uuid.MustParse("66666666-7777-4888-8999-aaaaaaaaaaaa")
	bookingID := uuid.MustParse("77777777-8888-4999-8aaa-bbbbbbbbbbbb")
	sessionID := uuid.MustParse("88888888-9999-4aaa-8bbb-cccccccccccc")
	sessionFixed := &fakeLiveSessionScope{
		jobs:       map[string]fakeLiveSessionJob{},
		fixedModel: true,
		fixedID:    sessionID,
	}
	starter := &fakeLiveSessionStarter{}
	deps := fakeLiveSessionDeps(tenantID, sessionFixed, starter)

	if err := processLiveSessionMessage(context.Background(), deps, tenantID.String(), bookingID, liveSessionEventType); err != nil {
		t.Fatalf("trigger: %v", err)
	}

	client := &fakeLiveSessionNATS{}
	cfg := &config.Config{Env: "dev", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	boot := deps
	boot.rlsCheck = fakeLiveSessionVenue
	boot.jsFactory = func(relay.NATSClient) (nats.JetStreamContext, error) { return nil, nil }
	boot.ensureStream = func(nats.JetStreamContext, *nats.StreamConfig) error { return nil }
	boot.runRelay = func(context.Context, relay.NATSClient, liveSessionTriggerDeps) {}
	boot.runConsumer = func(ctx context.Context, _ nats.JetStreamContext, _ liveSessionTriggerDeps) error {
		<-ctx.Done()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bootStop := startLiveSessionTrigger(ctx, cfg, new(bun.DB), starter, client, boot)
	defer bootStop()

	var rendered strings.Builder
	sawStart, sawRecord := false, false
	for _, entry := range logs.All() {
		fields := entry.ContextMap()
		rendered.WriteString(entry.Message)
		for k, v := range fields {
			rendered.WriteString(fmt.Sprintf(" %s=%v", k, v))
		}
		if entry.Message == "server: live.session relay+consumer starting" {
			sawStart = true
		}
		if entry.Message == "server: live.session trigger recorded" {
			sawRecord = true
			if fields["booking_prefix"] != liveSessionBookingPrefix(bookingID) {
				t.Fatalf("booking_prefix field = %v", fields["booking_prefix"])
			}
			if fields["tenant"] != tenantID.String() {
				t.Fatalf("tenant field = %v", fields["tenant"])
			}
		}
		if _, ok := fields["token"]; ok {
			t.Fatal("a token field reached the log")
		}
	}
	if !sawStart || !sawRecord {
		t.Fatalf("missing start/record log: start=%v record=%v", sawStart, sawRecord)
	}
	out := rendered.String()
	for _, forbidden := range []string{
		bookingID.String(), sessionID.String(),
		"Bearer ", "secret", "authorization",
	} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("log leaked %q: %s", forbidden, out)
		}
	}
}

// --- hermetic production-adapter venue ------------------------------------
// A no-network database/sql driver that records statements and answers
// current_schema() with the resolved tenant schema. It lets the REAL bun
// adapter chain (bunLiveSessionTenantScope → bunLiveSessionContextTx →
// bunLiveSessionJobStore) run in a test with a fake DSN/handle: no live
// Postgres, no NATS, no Temporal.

type liveSessionFakeVenue struct {
	mu        sync.Mutex
	stmts     []string
	schema    string
	requested []string
}

func (v *liveSessionFakeVenue) record(stmt string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stmts = append(v.stmts, stmt)
}
func (v *liveSessionFakeVenue) snapshot() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.stmts...)
}

type liveSessionFakeConnector struct{ venue *liveSessionFakeVenue }

func (c liveSessionFakeConnector) Connect(context.Context) (driver.Conn, error) {
	return &liveSessionFakeConn{venue: c.venue}, nil
}
func (liveSessionFakeConnector) Driver() driver.Driver { return liveSessionFakeDriver{} }

type liveSessionFakeDriver struct{}

func (liveSessionFakeDriver) Open(string) (driver.Conn, error) {
	return nil, fmt.Errorf("live.session fake driver: use the OpenDB connector")
}

type liveSessionFakeConn struct{ venue *liveSessionFakeVenue }

func (*liveSessionFakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, fmt.Errorf("live.session fake driver: no prepared statements")
}
func (*liveSessionFakeConn) Close() error { return nil }
func (c *liveSessionFakeConn) Begin() (driver.Tx, error) {
	c.venue.record("BEGIN")
	return &liveSessionFakeTx{conn: c}, nil
}
func (c *liveSessionFakeConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.venue.record(query)
	return liveSessionFakeResult{}, nil
}
func (c *liveSessionFakeConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.venue.record(query)
	lower := strings.ToLower(query)
	switch {
	case strings.Contains(lower, "current_schema"):
		return &liveSessionFakeRows{cols: []string{"current_schema"}, rows: [][]driver.Value{{c.venue.schema}}}, nil
	case strings.Contains(lower, "insert into") && strings.Contains(lower, "live_session_trigger_job"):
		// pgdialect renders the INSERT with RETURNING; answer it with the
		// inserted row so bun reports RowsAffected = 1.
		return &liveSessionFakeRows{
			cols: []string{"id", "created_at", "processed_at"},
			rows: [][]driver.Value{{uuid.New().String(), time.Now(), nil}},
		}, nil
	case strings.Contains(lower, "select") && strings.Contains(lower, "live_session_trigger_job"):
		// No job yet: the insert path mints the one session id.
		return &liveSessionFakeRows{cols: []string{"session_id", "workflow_id"}}, nil
	default:
		return &liveSessionFakeRows{cols: []string{"result"}}, nil
	}
}

type liveSessionFakeRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *liveSessionFakeRows) Columns() []string { return r.cols }
func (*liveSessionFakeRows) Close() error        { return nil }
func (r *liveSessionFakeRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

type liveSessionFakeResult struct{}

func (liveSessionFakeResult) LastInsertId() (int64, error) { return 0, nil }
func (liveSessionFakeResult) RowsAffected() (int64, error) { return 1, nil }

type liveSessionFakeTx struct{ conn *liveSessionFakeConn }

func (t *liveSessionFakeTx) Commit() error {
	t.conn.venue.record("COMMIT")
	return nil
}
func (t *liveSessionFakeTx) Rollback() error {
	t.conn.venue.record("ROLLBACK")
	return nil
}

func TestLiveSessionTriggerProductionScopeWiring(t *testing.T) {
	defer withLiveSessionLogger(t)()

	cfg := &config.Config{Env: "dev", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	// The exact builder RunWithDeps calls: production must wire a non-nil
	// opener from the already-loaded cfg.DatabaseURL.
	prod := liveSessionTriggerDepsForRun(cfg, nil, liveSessionTriggerDeps{})
	if prod.openScope == nil {
		t.Fatal("production deps builder left openScope nil")
	}
	// A test may still inject its own opener; the production default is not
	// allowed to overwrite it.
	injected := &fakeLiveSessionScope{jobs: map[string]fakeLiveSessionJob{}}
	if got := liveSessionTriggerDepsForRun(cfg, nil, liveSessionTriggerDeps{openScope: func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) {
		return injected, nil
	}}); got.openScope == nil {
		t.Fatal("injected opener was dropped")
	}

	tenantID := uuid.MustParse("99999999-aaaa-4bbb-8ccc-dddddddddddd")
	bookingID := uuid.MustParse("aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee")
	ch := authz.TenantChannel{Slug: "acme", TenantID: tenantID, Schema: "tenant_acme"}
	venue := &liveSessionFakeVenue{schema: ch.Schema}
	opener := openBunLiveSessionScopeWith(cfg.DatabaseURL, func(dsn, schema string) (*bun.DB, error) {
		if dsn != cfg.DatabaseURL {
			return nil, fmt.Errorf("factory dsn = %q", dsn)
		}
		venue.mu.Lock()
		venue.requested = append(venue.requested, schema)
		venue.mu.Unlock()
		return bun.NewDB(sql.OpenDB(liveSessionFakeConnector{venue: venue}), pgdialect.New()), nil
	})
	starter := &fakeLiveSessionStarter{}
	deps := liveSessionTriggerDeps{
		openScope:     opener,
		resolveTenant: func(context.Context, uuid.UUID) (authz.TenantChannel, error) { return ch, nil },
		workflows:     starter,
	}

	if err := processLiveSessionMessage(context.Background(), deps, tenantID.String(), bookingID, liveSessionEventType); err != nil {
		t.Fatalf("message through the real adapter chain: %v (statements: %v)", err, venue.snapshot())
	}
	if len(venue.requested) != 1 || venue.requested[0] != ch.Schema {
		t.Fatalf("tenant handle factory schemas = %v", venue.requested)
	}
	stmts := venue.snapshot()
	joined := strings.Join(stmts, " | ")
	if len(stmts) < 6 || !strings.Contains(stmts[1], `SET LOCAL search_path TO "tenant_acme"`) {
		t.Fatalf("search_path was not the first transaction statement: %v", stmts)
	}
	if !strings.Contains(joined, "set_config('app.current_tenant'") ||
		!strings.Contains(joined, "current_schema()") ||
		!strings.Contains(joined, "live_session_trigger_job") ||
		!strings.Contains(joined, "ON CONFLICT") ||
		stmts[len(stmts)-1] != "COMMIT" {
		t.Fatalf("real adapter chain did not run the full sequence: %s", joined)
	}
	for _, stmt := range stmts {
		if strings.Contains(strings.ToLower(stmt), "sessions") {
			t.Fatalf("consumer wrote a session statement: %s", stmt)
		}
	}
	prefix := fmt.Sprintf("%s:session:lifecycle:", tenantID.String())
	if len(starter.options) != 1 || !strings.HasPrefix(starter.options[0].ID, prefix) {
		t.Fatalf("workflow start options = %v", starter.options)
	}
	if _, err := uuid.Parse(strings.TrimPrefix(starter.options[0].ID, prefix)); err != nil {
		t.Fatalf("workflow id suffix is not the recorded session uuid: %q", starter.options[0].ID)
	}
}

// --- TKT-408: explicit dev opt-in boot posture -----------------------------
// Every fixture below is hermetic: no DSN, NATS, JetStream, Temporal or
// process-wide env beyond t.Setenv on the dedicated opt-in name. The
// unqualified venue fake reports the dev bootstrap role (superuser with
// BYPASSRLS); the boot probes record relay/consumer/fatal invocations on
// buffered channels so goroutine starts are observed deterministically.

func fakeLiveSessionUnqualifiedVenue(_ context.Context, _ db.RLSVenueQuerier) (db.RLSVenue, error) {
	return db.RLSVenue{Superuser: true, BypassRLS: true}, nil
}

type liveSessionBootFatalCall struct {
	msg    string
	reason string
}

type liveSessionBootProbe struct {
	client   *fakeLiveSessionNATS
	relay    chan struct{}
	consumer chan struct{}
	fatals   chan liveSessionBootFatalCall
}

func newLiveSessionBootProbe(check func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error)) (liveSessionTriggerDeps, *liveSessionBootProbe) {
	probe := &liveSessionBootProbe{
		client:   &fakeLiveSessionNATS{},
		relay:    make(chan struct{}, 4),
		consumer: make(chan struct{}, 4),
		fatals:   make(chan liveSessionBootFatalCall, 4),
	}
	deps := liveSessionTriggerDeps{
		rlsCheck: check,
		fatal: func(msg string, fields ...zap.Field) {
			call := liveSessionBootFatalCall{msg: msg}
			for _, field := range fields {
				if field.Key == "reason" {
					call.reason = field.String
				}
			}
			probe.fatals <- call
		},
		jsFactory:    func(relay.NATSClient) (nats.JetStreamContext, error) { return nil, nil },
		ensureStream: func(nats.JetStreamContext, *nats.StreamConfig) error { return nil },
		runRelay: func(context.Context, relay.NATSClient, liveSessionTriggerDeps) {
			probe.relay <- struct{}{}
		},
		runConsumer: func(ctx context.Context, _ nats.JetStreamContext, _ liveSessionTriggerDeps) error {
			probe.consumer <- struct{}{}
			<-ctx.Done()
			return nil
		},
	}
	return deps, probe
}

func awaitLiveSessionBootStart(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("%s did not start", what)
	}
}

func awaitLiveSessionBootFatal(t *testing.T, ch <-chan liveSessionBootFatalCall) liveSessionBootFatalCall {
	t.Helper()
	select {
	case call := <-ch:
		return call
	case <-time.After(time.Second):
		t.Fatal("fatal hook was not invoked")
		return liveSessionBootFatalCall{}
	}
}

func TestLiveSessionBootReasonDevAllowsUnqualifiedVenue(t *testing.T) {
	// TKT-408 close disposition: superseded by AC11. The shipped dev
	// relaxation is flag-gated, so the opt-in is part of this fixture.
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222",
		fakeLiveSessionUnqualifiedVenue, false)
	if reason != "" {
		t.Fatalf("dev relaxed-venue reason = %q, want empty", reason)
	}
}

func TestLiveSessionBootReasonProdRefusesUnqualifiedVenue(t *testing.T) {
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222",
		fakeLiveSessionUnqualifiedVenue, true)
	if reason == "" {
		t.Fatal("production accepted an unqualified venue")
	}
}

func TestLiveSessionBootReasonNilDBRefusesInBothModes(t *testing.T) {
	checks := 0
	check := func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
		checks++
		return db.RLSVenue{Superuser: true, BypassRLS: true}, nil
	}
	for _, production := range []bool{false, true} {
		if reason := liveSessionBootReason(context.Background(), nil, "nats://fake:4222", check, production); reason == "" {
			t.Fatalf("nil DB accepted with production=%v", production)
		}
	}
	if checks != 0 {
		t.Fatalf("venue checker called %d time(s) with a nil DB", checks)
	}
}

func TestLiveSessionBootReasonEmptyNATSRefusesInBothModes(t *testing.T) {
	checks := 0
	check := func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
		checks++
		return db.RLSVenue{Superuser: true, BypassRLS: true}, nil
	}
	for _, production := range []bool{false, true} {
		if reason := liveSessionBootReason(context.Background(), new(bun.DB), " \t ", check, production); reason == "" {
			t.Fatalf("blank NATS URL accepted with production=%v", production)
		}
	}
	if checks != 0 {
		t.Fatalf("venue checker called %d time(s) with a blank NATS URL", checks)
	}
}

func TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue(t *testing.T) {
	defer withLiveSessionLogger(t)()
	// TKT-408 close disposition: superseded by AC12; the dev start
	// outcome is reached only with the explicit opt-in.
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps, probe := newLiveSessionBootProbe(fakeLiveSessionUnqualifiedVenue)
	cfg := &config.Config{Env: "dev", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	stop := startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, probe.client, deps)
	if stop == nil {
		t.Fatal("dev relaxed boot returned a nil stop func")
	}
	defer stop()
	awaitLiveSessionBootStart(t, probe.relay, "relay")
	awaitLiveSessionBootStart(t, probe.consumer, "consumer")
	select {
	case call := <-probe.fatals:
		t.Fatalf("dev relaxed boot took the fatal path: %+v", call)
	default:
	}
}

func TestLiveSessionTriggerProdRefusesUnqualifiedVenue(t *testing.T) {
	defer withLiveSessionLogger(t)()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps, probe := newLiveSessionBootProbe(fakeLiveSessionUnqualifiedVenue)
	cfg := &config.Config{Env: "prod", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	stop := startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, probe.client, deps)
	if stop == nil {
		t.Fatal("production refusal returned a nil stop func")
	}
	call := awaitLiveSessionBootFatal(t, probe.fatals)
	if call.msg != "server: live.session boot refused" || call.reason == "" {
		t.Fatalf("production fatal = %+v, want refusal with a reason", call)
	}
	select {
	case <-probe.relay:
		t.Fatal("refused production boot started a relay")
	default:
	}
	select {
	case <-probe.consumer:
		t.Fatal("refused production boot started a consumer")
	default:
	}
	if probe.client.closes != 0 {
		t.Fatalf("refused boot closed the NATS client %d time(s)", probe.client.closes)
	}
}

func TestLiveSessionBootReasonRelaxedVenueFlagInDev(t *testing.T) {
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222",
		fakeLiveSessionUnqualifiedVenue, false)
	if reason != "" {
		t.Fatalf("dev flag-on reason = %q, want empty", reason)
	}
}

func TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd(t *testing.T) {
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222",
		fakeLiveSessionUnqualifiedVenue, true)
	if reason == "" {
		t.Fatal("production accepted the relaxed-venue flag")
	}
}

func TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue(t *testing.T) {
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222",
		fakeLiveSessionUnqualifiedVenue, false)
	if reason == "" {
		t.Fatal("flag-absent dev accepted an unqualified venue")
	}
}

func TestLiveSessionTriggerRelaxedFlagProdRefusesBoot(t *testing.T) {
	logs, restore := captureLiveSessionLogs(t)
	defer restore()
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps, probe := newLiveSessionBootProbe(fakeLiveSessionUnqualifiedVenue)
	cfg := &config.Config{Env: "prod", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	stop := startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, probe.client, deps)
	if stop == nil {
		t.Fatal("flag-on production refusal returned a nil stop func")
	}
	call := awaitLiveSessionBootFatal(t, probe.fatals)
	if call.msg != "server: live.session boot refused" || call.reason == "" {
		t.Fatalf("flag-on production fatal = %+v, want refusal with a reason", call)
	}
	for _, entry := range logs.All() {
		if entry.Message == "server: live.session relay/consumer skipped" {
			t.Fatal("flag-on production took warn-and-skip instead of FATAL")
		}
	}
	select {
	case <-probe.relay:
		t.Fatal("flag-on production refusal started a relay")
	default:
	}
	select {
	case <-probe.consumer:
		t.Fatal("flag-on production refusal started a consumer")
	default:
	}
}

func TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed(t *testing.T) {
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222",
		fakeLiveSessionUnqualifiedVenue, false)
	if reason != "" {
		t.Fatalf("dev flag-on reason = %q, want empty (start allowed)", reason)
	}
}

func TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer(t *testing.T) {
	defer withLiveSessionLogger(t)()
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps, probe := newLiveSessionBootProbe(fakeLiveSessionUnqualifiedVenue)
	cfg := &config.Config{Env: "dev", NATSURL: "nats://fake:4222", DatabaseURL: "postgres://fake/db"}
	stop := startLiveSessionTrigger(ctx, cfg, new(bun.DB), nil, probe.client, deps)
	if stop == nil {
		t.Fatal("dev flag-on boot returned a nil stop func")
	}
	defer stop()
	awaitLiveSessionBootStart(t, probe.relay, "relay")
	awaitLiveSessionBootStart(t, probe.consumer, "consumer")
	select {
	case call := <-probe.fatals:
		t.Fatalf("dev flag-on boot took the fatal path: %+v", call)
	default:
	}
	// Each seam starts exactly once: no second invocation is queued.
	select {
	case <-probe.relay:
		t.Fatal("relay started more than once")
	default:
	}
	select {
	case <-probe.consumer:
		t.Fatal("consumer started more than once")
	default:
	}
}

func TestLiveSessionBootReasonProdFlagOneReasonRefused(t *testing.T) {
	t.Setenv(config.CSPRNG_LIVE_SESSION_RELAXED_VENUE, "1")
	checks := 0
	check := func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
		checks++
		return db.RLSVenue{Superuser: true, BypassRLS: true}, nil
	}
	// The reason function has no fatal seam: it returns the class-only
	// refusal; the unchanged refuse closure turns it FATAL downstream.
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222", check, true)
	if reason == "" {
		t.Fatal("production flag-on reason was empty (flag relaxed the venue block)")
	}
	if checks != 0 {
		t.Fatalf("production flag-on measured the venue %d time(s)", checks)
	}
}

func TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited(t *testing.T) {
	// No t.Setenv: the flag stays at its empty default and the strict
	// db.CheckRLSVenue verdict applies in dev.
	reason := liveSessionBootReason(context.Background(), new(bun.DB), "nats://fake:4222",
		fakeLiveSessionUnqualifiedVenue, false)
	if reason == "" {
		t.Fatal("flag-absent dev accepted an unqualified venue (cited bar)")
	}
}
