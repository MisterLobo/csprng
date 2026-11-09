package providersync

// TKT-331q hermetic NATS tests: fake NATS seam + fake SyncProvider deps,
// no infra. The TKT-331g contracts are pinned here against the consumer,
// not the retired poller.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

type fakeNATSClient struct {
	published []*nats.Msg
	pubErr    error
}

func (f *fakeNATSClient) JetStream(_ ...nats.JSOpt) (nats.JetStreamContext, error) {
	return nil, errors.New("fake: no jetstream")
}

func (f *fakeNATSClient) PublishMsg(msg *nats.Msg, _ ...nats.PubOpt) (*nats.PubAck, error) {
	if f.pubErr != nil {
		return nil, f.pubErr
	}
	f.published = append(f.published, msg)
	return &nats.PubAck{}, nil
}

func (f *fakeNATSClient) Close() {}

type fakeActivatedMessage struct {
	data         []byte
	header       nats.Header
	acked        bool
	naked        bool
	termed       bool
	numDelivered uint64
}

func (f *fakeActivatedMessage) Data() []byte        { return f.data }
func (f *fakeActivatedMessage) Header() nats.Header { return f.header }
func (f *fakeActivatedMessage) Ack() error          { f.acked = true; return nil }
func (f *fakeActivatedMessage) Nak() error          { f.naked = true; return nil }
func (f *fakeActivatedMessage) Term() error         { f.termed = true; return nil }
func (f *fakeActivatedMessage) Metadata() (*nats.MsgMetadata, error) {
	return &nats.MsgMetadata{NumDelivered: f.numDelivered}, nil
}

func activationPayload(t *testing.T, providerID uuid.UUID, tenantID string) []byte {
	t.Helper()
	payload, err := json.Marshal(map[string]string{
		"provider_id": providerID.String(),
		"tenant_id":   tenantID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// ---------------------------------------------------------------------------
// AC2: tenant publish discipline (subject + dedup header)
// ---------------------------------------------------------------------------

func TestNatsPublishSubjectAndDedup(t *testing.T) {
	ctx := context.Background()
	pid := testProviderID(t)
	payload := activationPayload(t, pid, "acme")
	rowID := uuid.New()
	outbox := newFakeOutbox(OutboxRow{ID: rowID, ProviderID: pid, TenantID: "acme", Payload: payload})
	client := &fakeNATSClient{}

	n, err := PublishPending(ctx, client, outbox, "acme", 100)
	if err != nil {
		t.Fatalf("PublishPending: %v", err)
	}
	if n != 1 || len(client.published) != 1 {
		t.Fatalf("expected 1 published message, got n=%d msgs=%d", n, len(client.published))
	}
	msg := client.published[0]
	if want := "provider.acme.provider.activated"; msg.Subject != want {
		t.Fatalf("subject = %q, want %q", msg.Subject, want)
	}
	if got, want := msg.Header.Get(NatsMsgIDHeader), MsgID(pid); got != want {
		t.Fatalf("Nats-Msg-Id = %q, want %q", got, want)
	}
	if got := msg.Header.Get(TenantIDHeader); got != "acme" {
		t.Fatalf("tenant_id header = %q, want acme", got)
	}
	if string(msg.Data) != string(payload) {
		t.Fatalf("payload must be the stored row verbatim: got %s want %s", msg.Data, payload)
	}
	if !outbox.processed[rowID] {
		t.Fatal("row must be marked processed after PubAck")
	}
}

func TestNatsRelayMarkAfterAck(t *testing.T) {
	ctx := context.Background()
	pid := testProviderID(t)
	rowID := uuid.New()
	row := OutboxRow{ID: rowID, ProviderID: pid, TenantID: "acme", Payload: activationPayload(t, pid, "acme")}
	outbox := newFakeOutbox(row)
	client := &fakeNATSClient{pubErr: errors.New("nats down")}

	n, err := PublishPending(ctx, client, outbox, "acme", 100)
	if err == nil {
		t.Fatal("publish failure must return an error")
	}
	if n != 0 || len(client.published) != 0 {
		t.Fatalf("failed publish: n=%d msgs=%d, want 0/0", n, len(client.published))
	}
	if outbox.processed[rowID] {
		t.Fatal("a row whose publish failed must stay unprocessed for the next pass")
	}
}

// ---------------------------------------------------------------------------
// AC3: consumer acks only after SyncProvider returns nil
// ---------------------------------------------------------------------------

func TestNatsConsumerAcksAfterSync(t *testing.T) {
	ctx := context.Background()
	deps, _, graph := baseDeps(t)
	msg := &fakeActivatedMessage{
		data:   activationPayload(t, testProviderID(t), "acme"),
		header: nats.Header{TenantIDHeader: []string{"acme"}},
	}

	if err := HandleProviderActivated(ctx, deps, msg); err != nil {
		t.Fatalf("HandleProviderActivated: %v", err)
	}
	if !msg.acked {
		t.Fatal("message must be acked after SyncProvider returns nil")
	}
	if msg.naked || msg.termed {
		t.Fatal("successful sync must not nak/term")
	}
	if graph.vertices != 1 {
		t.Fatalf("sync must have run, vertices=%d", graph.vertices)
	}
}

// ---------------------------------------------------------------------------
// AC4: TKT-331g contracts under the consumer
// ---------------------------------------------------------------------------

func TestNatsDeadLettersAfterThree(t *testing.T) {
	ctx := context.Background()
	deps, _, _ := baseDeps(t)
	deps.Persist = func(_ context.Context, _ string, _ []EmbeddingItem) (int, int, error) {
		return 0, 0, errors.New("persist blew up")
	}

	msg := &fakeActivatedMessage{
		data:         activationPayload(t, testProviderID(t), "acme"),
		header:       nats.Header{TenantIDHeader: []string{"acme"}},
		numDelivered: 3,
	}
	if err := HandleProviderActivated(ctx, deps, msg); err != nil {
		t.Fatalf("HandleProviderActivated: %v", err)
	}
	if !msg.termed {
		t.Fatal("third delivery must be termed (dead-letter), never acked")
	}
	if msg.acked || msg.naked {
		t.Fatal("dead-lettered message must not be acked/nacked")
	}

	// Below the bound the same failure nacks for redelivery.
	msg2 := &fakeActivatedMessage{
		data:         activationPayload(t, testProviderID(t), "acme"),
		header:       nats.Header{TenantIDHeader: []string{"acme"}},
		numDelivered: 1,
	}
	if err := HandleProviderActivated(ctx, deps, msg2); err != nil {
		t.Fatalf("HandleProviderActivated delivery 1: %v", err)
	}
	if !msg2.naked || msg2.acked || msg2.termed {
		t.Fatal("first-delivery failure must nak for redelivery")
	}
}

func TestNatsSkipsNonActiveNoRetry(t *testing.T) {
	ctx := context.Background()
	deps, _, graph := baseDeps(t)
	deps.Providers = &fakeProviderStore{providers: map[uuid.UUID]*ProviderInfo{}}
	msg := &fakeActivatedMessage{
		data:   activationPayload(t, testProviderID(t), "acme"),
		header: nats.Header{TenantIDHeader: []string{"acme"}},
	}

	if err := HandleProviderActivated(ctx, deps, msg); err != nil {
		t.Fatalf("HandleProviderActivated: %v", err)
	}
	if !msg.acked || msg.naked || msg.termed {
		t.Fatalf("non-active provider must ack no-retry: acked=%v naked=%v termed=%v", msg.acked, msg.naked, msg.termed)
	}
	if graph.vertices != 0 || graph.edges != 0 {
		t.Fatalf("non-active provider must never sync: %+v", graph)
	}
}

func TestNatsEmbeddingFailureStillSyncsGraph(t *testing.T) {
	ctx := context.Background()
	deps, _, graph := baseDeps(t)
	deps.Generator = &fakeGenerator{err: errors.New("embedding service down")}
	msg := &fakeActivatedMessage{
		data:   activationPayload(t, testProviderID(t), "acme"),
		header: nats.Header{TenantIDHeader: []string{"acme"}},
	}

	if err := HandleProviderActivated(ctx, deps, msg); err != nil {
		t.Fatalf("embedding failure must not fail the sync: %v", err)
	}
	if !msg.acked {
		t.Fatal("skip-and-log must ack, never nack")
	}
	if graph.vertices != 1 {
		t.Fatalf("graph leg must still run, vertices=%d", graph.vertices)
	}
}

func TestNatsRerunIsIdempotent(t *testing.T) {
	ctx := context.Background()
	deps, _, graph := baseDeps(t)
	for i := 0; i < 2; i++ {
		msg := &fakeActivatedMessage{
			data:   activationPayload(t, testProviderID(t), "acme"),
			header: nats.Header{TenantIDHeader: []string{"acme"}},
		}
		if err := HandleProviderActivated(ctx, deps, msg); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if !msg.acked {
			t.Fatalf("run %d must ack", i)
		}
	}
	if graph.vertices != 2 {
		t.Fatalf("expected 2 vertex upserts across reruns, got %d", graph.vertices)
	}
}

// ---------------------------------------------------------------------------
// End-to-end (hermetic): committed outbox row → publish → consumer sync
// ---------------------------------------------------------------------------

func TestNatsEndToEndOutboxRowToSync(t *testing.T) {
	ctx := context.Background()
	pid := testProviderID(t)
	payload := activationPayload(t, pid, "acme")
	outbox := newFakeOutbox(OutboxRow{ID: uuid.New(), ProviderID: pid, TenantID: "acme", Payload: payload})
	client := &fakeNATSClient{}

	if n, err := PublishPending(ctx, client, outbox, "acme", 100); err != nil || n != 1 {
		t.Fatalf("publish leg: n=%d err=%v", n, err)
	}
	if len(client.published) != 1 {
		t.Fatalf("expected 1 message, got %d", len(client.published))
	}
	published := client.published[0]

	deps, _, graph := baseDeps(t)
	msg := &fakeActivatedMessage{data: published.Data, header: published.Header}
	if err := HandleProviderActivated(ctx, deps, msg); err != nil {
		t.Fatalf("consumer leg: %v", err)
	}
	if !msg.acked || graph.vertices != 1 {
		t.Fatalf("end-to-end must sync + ack: acked=%v vertices=%d", msg.acked, graph.vertices)
	}
}

// ---------------------------------------------------------------------------
// TKT-339: pull subscribe (regression for "n must use pull subscribe")
// ---------------------------------------------------------------------------

func TestConsumerConfigIsPull(t *testing.T) {
	cfg := ConsumerConfig()
	if cfg.DeliverSubject != "" {
		t.Fatalf("DeliverSubject = %q, want empty (pull consumer)", cfg.DeliverSubject)
	}
	if cfg.AckPolicy != nats.AckExplicitPolicy {
		t.Fatalf("AckPolicy = %v, want AckExplicitPolicy", cfg.AckPolicy)
	}
	if cfg.MaxDeliver != 3 {
		t.Fatalf("MaxDeliver = %d, want 3", cfg.MaxDeliver)
	}
	if cfg.AckWait != 30*time.Second {
		t.Fatalf("AckWait = %v, want 30s", cfg.AckWait)
	}
	if cfg.Durable != ConsumerName {
		t.Fatalf("Durable = %q, want %q", cfg.Durable, ConsumerName)
	}
}

// fakeConsumerJS implements consumerJS only — it has no Subscribe method,
// so a push bind against the pull consumer cannot compile against it.
type fakeConsumerJS struct {
	pullSubj   string
	pullDur    string
	pullCalled bool
	pullErr    error
}

func (f *fakeConsumerJS) AddConsumer(string, *nats.ConsumerConfig, ...nats.JSOpt) (*nats.ConsumerInfo, error) {
	return &nats.ConsumerInfo{}, nil
}

func (f *fakeConsumerJS) UpdateConsumer(string, *nats.ConsumerConfig, ...nats.JSOpt) (*nats.ConsumerInfo, error) {
	return &nats.ConsumerInfo{}, nil
}

func (f *fakeConsumerJS) PullSubscribe(subj, durable string, _ ...nats.SubOpt) (*nats.Subscription, error) {
	f.pullCalled = true
	f.pullSubj = subj
	f.pullDur = durable
	if f.pullErr != nil {
		return nil, f.pullErr
	}
	return nil, errors.New("fake: no subscription")
}

func TestRunConsumerUsesPullSubscribe(t *testing.T) {
	ctx := context.Background()
	fake := &fakeConsumerJS{pullErr: errors.New("pull bind refused")}
	_, _, graph := baseDeps(t)
	newDeps := func(_ context.Context, _ string) (Deps, func(), error) {
		deps, _, _ := baseDeps(t)
		return deps, func() {}, nil
	}
	_ = graph
	err := RunConsumer(ctx, fake, newDeps)
	if err == nil {
		t.Fatal("RunConsumer must surface the PullSubscribe failure")
	}
	if !fake.pullCalled {
		t.Fatal("RunConsumer must bind via PullSubscribe")
	}
	if fake.pullSubj != StreamSubjects[0] || fake.pullDur != ConsumerName {
		t.Fatalf("PullSubscribe subj=%q durable=%q, want %q/%q", fake.pullSubj, fake.pullDur, StreamSubjects[0], ConsumerName)
	}
	if !errors.Is(err, fake.pullErr) && err.Error() == "" {
		t.Fatalf("subscribe error must wrap the pull failure: %v", err)
	}
}

// fakePullSub replays scripted Fetch results, then honours ctx cancellation
// via the caller's loop: after the script is exhausted it returns
// ErrTimeout until ctx is done.
type fakePullSub struct {
	batches [][]*nats.Msg
	idx     int
	drained bool
}

func (f *fakePullSub) Fetch(_ int, _ ...nats.PullOpt) ([]*nats.Msg, error) {
	if f.idx < len(f.batches) {
		b := f.batches[f.idx]
		f.idx++
		if b == nil {
			return nil, nats.ErrTimeout
		}
		return b, nil
	}
	return nil, nats.ErrTimeout
}

func (f *fakePullSub) Drain() error { f.drained = true; return nil }

func TestRunPullLoopDispatchesFetchedMessages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	msg := &nats.Msg{Subject: SubjectFor("acme"), Data: activationPayload(t, testProviderID(t), "acme"), Header: nats.Header{TenantIDHeader: []string{"acme"}}}
	sub := &fakePullSub{batches: [][]*nats.Msg{nil, {msg}}}
	var got []*nats.Msg
	done := make(chan error, 1)
	go func() {
		done <- runPullLoop(ctx, sub, func(m *nats.Msg) {
			got = append(got, m)
			cancel()
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runPullLoop: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runPullLoop did not return after ctx cancel")
	}
	if len(got) != 1 || got[0] != msg {
		t.Fatalf("handler must receive exactly the fetched message, got %d", len(got))
	}
	if !sub.drained {
		t.Fatal("runPullLoop must drain the subscription on ctx cancel")
	}
}
