package server

// TKT-207ab — hermetic tests for the live-session trigger relay/consumer.
// No DSN, no NATS, no Temporal: every dependency is a fake behind the
// relay.NATSClient / tenant-scope / workflow-starter seams.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/db"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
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
}

func (f *fakeLiveSessionJobStore) Record(_ context.Context, _ string, _ uuid.UUID) (uuid.UUID, string, error) {
	f.recorded++
	return f.sessionID, f.workflowID, f.err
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
func (f *fakeLiveSessionScope) Close() error { f.closes++; return nil }

type fakeLiveSessionRun struct{}

func (fakeLiveSessionRun) Get(context.Context, any) error { return nil }
func (fakeLiveSessionRun) GetID() string                  { return "" }

type fakeLiveSessionStarter struct {
	options   []client.StartWorkflowOptions
	workflows []any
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

func fakeLiveSessionDeps(tenantID uuid.UUID, scope liveSessionTenantScope, starter workflowStarter) liveSessionTriggerDeps {
	ch := authz.TenantChannel{Slug: "acme", TenantID: tenantID, Schema: "tenant_acme"}
	return liveSessionTriggerDeps{
		resolveTenant: func(context.Context, uuid.UUID) (authz.TenantChannel, error) { return ch, nil },
		openScope:     func(context.Context, authz.TenantChannel) (liveSessionTenantScope, error) { return scope, nil },
		workflows:     starter,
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
		}); !strings.Contains(reason, "BYPASSRLS") {
		t.Fatalf("BYPASSRLS verdict = %q", reason)
	}
	if reason := liveSessionBootReason(ctx, new(bun.DB), "nats://fake:4222",
		func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error) {
			return db.RLSVenue{Superuser: true}, nil
		}); !strings.Contains(reason, "superuser") {
		t.Fatalf("superuser verdict = %q", reason)
	}
	if reason := liveSessionBootReason(ctx, new(bun.DB), "nats://fake:4222", fakeLiveSessionVenue); reason != "" {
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
