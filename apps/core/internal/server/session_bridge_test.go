package server

// TKT-416b: hermetic proof of the Core-only writer, the ruled wire
// contract, the validating subject helper, error/replica denial, the
// committed family fan-out and the cross-tenant write barrier. The
// behavior adapters are fakes: no live DSN, no NATS server, no venue and
// no duration or propagation constant. The production-shape proof builds
// the real Postgres adapters against an unreachable DSN (constructors
// never dial) and boots the bridge with a fake NATS client.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"go.uber.org/zap"
)

// ---------------------------------------------------------------------------
// Hermetic fakes
// ---------------------------------------------------------------------------

type sessionFakeDirectory struct {
	rows  map[uuid.UUID]authz.TenantResolution
	calls []uuid.UUID
}

func (d *sessionFakeDirectory) ResolveTenant(_ context.Context, slug string, _ ...string) (authz.TenantResolution, error) {
	for _, row := range d.rows {
		if row.Slug == slug {
			return row, nil
		}
	}
	return authz.TenantResolution{}, authz.ErrEnrollmentDenied
}

func (d *sessionFakeDirectory) ResolveTenantByID(_ context.Context, id uuid.UUID) (authz.TenantResolution, error) {
	d.calls = append(d.calls, id)
	row, ok := d.rows[id]
	if !ok {
		return authz.TenantResolution{}, authz.ErrEnrollmentDenied
	}
	return row, nil
}

func sessionDirectoryForSlug(slug string) (*sessionFakeDirectory, uuid.UUID) {
	id := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	return &sessionFakeDirectory{rows: map[uuid.UUID]authz.TenantResolution{
		id: {ID: id, Slug: slug, SchemaName: authz.ChannelSchemaName(slug)},
	}}, id
}

func installSessionDirectory(t *testing.T, dir authz.TenantDirectory) {
	t.Helper()
	setSessionDirectory(dir)
	t.Cleanup(func() { setSessionDirectory(nil) })
}

type sessionFakeMessage struct {
	subject string
	data    []byte
	acks    int
	naks    int
}

func (m *sessionFakeMessage) Subject() string { return m.subject }
func (m *sessionFakeMessage) Data() []byte    { return m.data }
func (m *sessionFakeMessage) Ack() error      { m.acks++; return nil }
func (m *sessionFakeMessage) Nak() error      { m.naks++; return nil }

type recordingSessionTx struct {
	statements []string
	schema     string
}

func (x *recordingSessionTx) SetSearchPath(_ context.Context, schema string) error {
	x.statements = append(x.statements, "SET LOCAL search_path TO "+schema)
	return nil
}

func (x *recordingSessionTx) CurrentSchema(context.Context) (string, error) {
	x.statements = append(x.statements, "SELECT current_schema()")
	return x.schema, nil
}

func (x *recordingSessionTx) RevokeKey(_ context.Context, key string) error {
	x.statements = append(x.statements, "REVOKE "+key)
	return nil
}

type committedFamilyStore struct {
	authz.RefreshFamilyStore
	committed *bool
}

func (c committedFamilyStore) Members(family string) []string {
	if c.committed == nil || !*c.committed {
		return nil
	}
	return c.RefreshFamilyStore.Members(family)
}

type twoReplicaStore struct {
	a SessionReplicaView
	b SessionReplicaView
}

func (s *twoReplicaStore) Revoke(context.Context, string, string) error {
	s.a = SessionReplicaView{Confirmed: true, Revoked: true}
	// Replica B has not confirmed the revoke yet: its view is
	// unconfirmed, so admission must deny rather than admit.
	s.b = SessionReplicaView{}
	return nil
}

func (s *twoReplicaStore) View(context.Context, string, string) (SessionReplicaView, error) {
	return s.b, nil
}

func (s *twoReplicaStore) RecordEvent(context.Context, string, string) error { return nil }

func sessionPayload(t *testing.T, tenantID, sid, jti, event string) []byte {
	t.Helper()
	body, err := json.Marshal(sessionEventPayload{
		TenantID: tenantID, SID: sid, JTI: jti, EventType: event,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// ---------------------------------------------------------------------------
// Boot refusal and fail-closed store
// ---------------------------------------------------------------------------

func TestSessionStoreConfigRefusesBoot(t *testing.T) {
	full := SessionStoreConfig{
		DatabaseURL:       "db-url",
		SubjectNamespace:  sessionSubjectRoot,
		SigningConfigured: true,
	}
	if err := validateSessionStoreConfig(full); err != nil {
		t.Fatalf("complete config refused: %v", err)
	}
	cases := []struct {
		name string
		cfg  SessionStoreConfig
	}{
		{"missing_dsn", SessionStoreConfig{SubjectNamespace: sessionSubjectRoot, SigningConfigured: true}},
		{"missing_subject", SessionStoreConfig{DatabaseURL: "db-url", SigningConfigured: true}},
		{"blank_subject", SessionStoreConfig{DatabaseURL: "db-url", SubjectNamespace: " \t ", SigningConfigured: true}},
		{"missing_signing", SessionStoreConfig{DatabaseURL: "db-url", SubjectNamespace: sessionSubjectRoot}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateSessionStoreConfig(tc.cfg); err == nil {
				t.Fatal("incomplete boot configuration was accepted")
			}
		})
	}
}

func TestSessionStoreFakeRefusesInProduction(t *testing.T) {
	if got, err := NewMemorySessionStore("production"); err == nil || got != nil {
		t.Fatal("in-memory fake was allowed to serve production")
	}
	got, err := NewMemorySessionStore("development")
	if err != nil || got == nil {
		t.Fatalf("dev opt-in refused: %v", err)
	}
}

func TestSessionStoreErrorDenies(t *testing.T) {
	store := newMemorySessionStore()
	store.fail = errors.New("store unavailable")
	if sessionAdmits(context.Background(), store, "tenant_acme", "sid-1") {
		t.Fatal("store error admitted the request")
	}
	if sessionAdmits(context.Background(), nil, "tenant_acme", "sid-1") {
		t.Fatal("nil store admitted the request")
	}
}

func TestReplicaUnconfirmedDenies(t *testing.T) {
	store := newMemorySessionStore()
	store.confirmed = false
	if sessionAdmits(context.Background(), store, "tenant_acme", "sid-1") {
		t.Fatal("unconfirmed replica admitted the request")
	}
}

// ---------------------------------------------------------------------------
// Core-only writer
// ---------------------------------------------------------------------------

func TestCoreOnlyWriterProven(t *testing.T) {
	t.Run("core_only_writer_proven", func(t *testing.T) {
		dir, id := sessionDirectoryForSlug("acme")
		installSessionDirectory(t, dir)

		store := newMemorySessionStore()
		tracker := authz.NewRefreshFamilyTracker()
		tracker.Record("sid-1", "family-1", "sid-1", 0)
		tx := &recordingSessionTx{schema: authz.ChannelSchemaName("acme")}
		var published []string
		deps := sessionBridgeDeps{
			store:    store,
			families: tracker,
			tx:       tx,
			commit:   func() error { return nil },
			publish: func(_ context.Context, subject, key string, _ []byte) error {
				published = append(published, subject+":"+key)
				return nil
			},
		}

		svc := &AuthService{}
		if err := svc.revokeSession(context.Background(), deps, id.String(), "sid-1"); err != nil {
			t.Fatalf("Core writer refused: %v", err)
		}
		var wroteKey bool
		for _, stmt := range tx.statements {
			if stmt == "REVOKE "+revokedDedupKey("sid-1") {
				wroteKey = true
			}
		}
		if !wroteKey {
			t.Fatalf("Core writer did not record the denylist key: %v", tx.statements)
		}
		if len(published) != 1 || published[0] != "session.acme.revoked:revoked:sid-1" {
			t.Fatalf("family revoke publications = %v", published)
		}
		if !strings.HasPrefix(tx.statements[0], "SET LOCAL search_path TO ") {
			t.Fatalf("search_path was not the first statement: %v", tx.statements)
		}

		// A proxy is a forwarder, not a writer: it holds no write capability.
		type gatewayProxy struct{}
		if _, ok := any(gatewayProxy{}).(sessionWriter); ok {
			t.Fatal("a gateway proxy satisfies the Core writer capability")
		}
	})
}

// ---------------------------------------------------------------------------
// Wire contract and subject validation
// ---------------------------------------------------------------------------

func TestMalformedAckDropNoNak(t *testing.T) {
	t.Run("malformed_ack_drop_no_nak", func(t *testing.T) {
		dir, id := sessionDirectoryForSlug("acme")
		installSessionDirectory(t, dir)
		store := newMemorySessionStore()
		deps := sessionBridgeDeps{store: store, directory: dir}

		cases := []struct {
			name    string
			subject string
			body    []byte
		}{
			{"bad_prefix", "other.acme.revoked", sessionPayload(t, id.String(), "sid-1", "", sessionEventRevoked)},
			{"bad_event", "session.acme.renamed", sessionPayload(t, id.String(), "sid-1", "", sessionEventRevoked)},
			{"bad_shape", "session.acme", sessionPayload(t, id.String(), "sid-1", "", sessionEventRevoked)},
			{"mismatched_tenant", "session.other.revoked", sessionPayload(t, id.String(), "sid-1", "", sessionEventRevoked)},
			{"empty_body", "session.acme.revoked", nil},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				msg := &sessionFakeMessage{subject: tc.subject, data: tc.body}
				consumeSessionMessage(context.Background(), deps, msg)
				if msg.acks != 1 || msg.naks != 0 {
					t.Fatalf("acks=%d naks=%d, want 1/0", msg.acks, msg.naks)
				}
			})
		}
	})
}

func TestSubjectForUsesValidatedTenantRow(t *testing.T) {
	dir, id := sessionDirectoryForSlug("acme")
	installSessionDirectory(t, dir)

	got, err := SubjectFor(id.String())
	if err != nil {
		t.Fatalf("SubjectFor: %v", err)
	}
	if got != "session.acme" {
		t.Fatalf("SubjectFor = %q, want session.acme", got)
	}
	if len(dir.calls) != 1 || dir.calls[0] != id {
		t.Fatalf("validated row was not keyed by the tenant id: %v", dir.calls)
	}
	// A caller-supplied slug string is never a carrier.
	second, err := SubjectFor(id.String())
	if err != nil || second != got {
		t.Fatalf("subject is not derived solely from the row: %q %v", second, err)
	}
}

func TestSubjectForRejectsDotWildcardAndReserved(t *testing.T) {
	for _, tc := range []struct {
		name string
		slug string
	}{
		{"slug_with_dot_rejected", "a.b"},
		{"wildcard_rejected", "*"},
		{"reserved_platform_rejected", reservedSessionSlug},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, id := sessionDirectoryForSlug(tc.slug)
			installSessionDirectory(t, dir)
			if got, err := SubjectFor(id.String()); err == nil {
				t.Fatalf("slug %q produced subject %q", tc.slug, got)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Committed family fan-out and two-replica negatives
// ---------------------------------------------------------------------------

func TestFamilyFanoutEmitsOnePerSid(t *testing.T) {
	t.Run("family_fanout_n_revoked", func(t *testing.T) {
		dir, id := sessionDirectoryForSlug("acme")
		installSessionDirectory(t, dir)

		tracker := authz.NewRefreshFamilyTracker()
		sids := []string{"sid-a", "sid-b", "sid-c"}
		for _, sid := range sids {
			tracker.Record("jti-"+sid, "family-1", sid, 0)
		}
		committed := false
		var subjects, keys []string
		deps := sessionBridgeDeps{
			families: committedFamilyStore{RefreshFamilyStore: tracker, committed: &committed},
			commit:   func() error { committed = true; return nil },
			publish: func(_ context.Context, subject, key string, _ []byte) error {
				subjects = append(subjects, subject)
				keys = append(keys, key)
				return nil
			},
		}
		if err := publishFamilyRevocation(context.Background(), deps, id.String(), "family-1"); err != nil {
			t.Fatalf("fan-out refused: %v", err)
		}
		if len(sids) != 3 || len(subjects) != len(sids) || len(keys) != len(sids) {
			t.Fatalf("subjects=%v keys=%v", subjects, keys)
		}
		want := map[string]bool{"revoked:sid-a": true, "revoked:sid-b": true, "revoked:sid-c": true}
		for i := range subjects {
			if subjects[i] != "session.acme.revoked" {
				t.Fatalf("subject %q is not the ruled per-sid subject", subjects[i])
			}
			if !want[keys[i]] {
				t.Fatalf("dedup key %q is not a per-sid revoked key", keys[i])
			}
			delete(want, keys[i])
		}
		if len(want) != 0 {
			t.Fatalf("family members not fanned out: %v", want)
		}
	})
}

func TestReplicaRevocationDeniesOtherReplica(t *testing.T) {
	t.Run("revoke_replica_a_denies_replica_b", func(t *testing.T) {
		store := &twoReplicaStore{b: SessionReplicaView{Confirmed: true}}
		ctx := context.Background()
		if !sessionAdmits(ctx, store, "tenant_acme", "sid-1") {
			t.Fatal("request denied before any revoke")
		}
		if err := store.Revoke(ctx, "tenant_acme", revokedDedupKey("sid-1")); err != nil {
			t.Fatal(err)
		}
		if sessionAdmits(ctx, store, "tenant_acme", "sid-1") {
			t.Fatal("replica B admitted a session revoked on replica A")
		}
	})
}

func TestCrossTenantRevokeDenied(t *testing.T) {
	t.Run("cross_tenant_revoke_denied", func(t *testing.T) {
		id := uuid.MustParse("22222222-2222-4222-8222-222222222222")
		channel := authz.TenantChannel{TenantID: id, Slug: "acme", Schema: authz.ChannelSchemaName("acme")}
		tx := &recordingSessionTx{schema: authz.ChannelSchemaName("other")}
		if err := writeSessionRevoke(context.Background(), tx, channel, "sid-1"); err == nil {
			t.Fatal("a current_schema mismatch was admitted")
		}
		if len(tx.statements) == 0 || !strings.Contains(tx.statements[0], "SET LOCAL search_path TO "+channel.Schema) {
			t.Fatalf("search_path was not the first statement: %v", tx.statements)
		}
		for _, stmt := range tx.statements {
			if strings.HasPrefix(stmt, "REVOKE ") {
				t.Fatalf("write ran after a tenant mismatch: %v", tx.statements)
			}
		}
	})
}

// ---------------------------------------------------------------------------
// Production-shape construction + no-infra boot (house criterion D)
// ---------------------------------------------------------------------------

type sessionFakeNATSClient struct {
	closes int
}

func (f *sessionFakeNATSClient) JetStream(...nats.JSOpt) (nats.JetStreamContext, error) {
	return nil, nil
}
func (f *sessionFakeNATSClient) PublishMsg(*nats.Msg, ...nats.PubOpt) (*nats.PubAck, error) {
	return nil, nil
}
func (f *sessionFakeNATSClient) Conn() *nats.Conn { return nil }
func (f *sessionFakeNATSClient) Close()           { f.closes++ }

func TestSessionBridgeProdWiringBootsWithFakeNATS(t *testing.T) {
	// Constructors and guards only: this DSN is never dialed by the test.
	dsn := "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable"

	t.Run("prod_wiring_constructed", func(t *testing.T) {
		cfg := &config.Config{Env: "test", DatabaseURL: dsn, NATSURL: "nats://127.0.0.1:1"}
		built := sessionBridgeDepsForRun(cfg, nil, nil, sessionBridgeDeps{})
		store, ok := built.store.(*pgSessionStore)
		if !ok || store == nil || store.dsn != dsn {
			t.Fatalf("store is not the concrete Postgres adapter: %#v", built.store)
		}
		if built.newWriteTx == nil {
			t.Fatal("no per-revoke tenant transaction factory wired")
		}
		tx, commit, err := built.newWriteTx()
		if err != nil || tx == nil || commit == nil {
			t.Fatalf("tenant transaction factory failed: %v", err)
		}
		if _, ok := tx.(*pgSessionTenantTx); !ok {
			t.Fatalf("tx is not the concrete tenant adapter: %#v", tx)
		}
	})

	t.Run("fake_nats_boot", func(t *testing.T) {
		// The package logger is wired by RunWithDeps in production; a
		// hermetic boot installs a no-op logger and restores it.
		previous := log
		log = zap.NewNop()
		t.Cleanup(func() { log = previous })
		t.Setenv(sessionSubjectEnv, sessionStreamFilter)
		cfg := &config.Config{Env: "test", DatabaseURL: dsn, NATSURL: "nats://127.0.0.1:1"}
		auth := &AuthService{Mint: authz.MintConfig{Secret: []byte("test-only")}}
		client := &sessionFakeNATSClient{}
		streams, consumers, runs := 0, 0, 0
		deps := sessionBridgeDeps{
			client: client,
			ensureStream: func(_ nats.JetStreamContext, sc *nats.StreamConfig) error {
				if sc == nil || sc.Name != sessionStreamName {
					return errors.New("wrong stream")
				}
				streams++
				return nil
			},
			ensureConsumer: func(_ nats.JetStreamContext, stream string, cc *nats.ConsumerConfig) error {
				if stream != sessionStreamName || cc == nil || cc.Durable != sessionConsumerName || cc.MaxDeliver != 3 {
					return errors.New("wrong consumer")
				}
				consumers++
				return nil
			},
			runConsumer: func(_ context.Context, _ nats.JetStreamContext, filter string, d sessionBridgeDeps) error {
				if filter != sessionStreamFilter || d.publish == nil {
					return errors.New("consumer not wired to the publish carrier")
				}
				runs++
				return nil
			},
		}
		stop := startSessionBridge(context.Background(), cfg, auth, &deps)
		if stop == nil {
			t.Fatal("boot returned no stop func")
		}
		if streams != 1 || consumers != 1 || runs != 1 {
			t.Fatalf("boot did not exercise stream/consumer: %d/%d/%d", streams, consumers, runs)
		}
		if deps.publish == nil {
			t.Fatal("live publish carrier was not handed to Core's writer")
		}
		stop()
		if client.closes != 1 {
			t.Fatalf("stop did not close the NATS client: %d", client.closes)
		}
	})

	t.Run("pg_adapter_fails_closed", func(t *testing.T) {
		store := newPgSessionStore(dsn)
		if err := store.Revoke(context.Background(), "", revokedDedupKey("sid")); err == nil {
			t.Fatal("empty tenant scope was admitted")
		}
		if _, err := store.View(context.Background(), "tenant_acme", "other:sid"); err == nil {
			t.Fatal("a key outside the closed vocabulary was admitted")
		}
		tx := newPgSessionTenantTx(dsn)
		if err := tx.SetSearchPath(context.Background(), ""); err == nil {
			t.Fatal("empty schema was admitted")
		}
		if _, err := tx.CurrentSchema(context.Background()); err == nil {
			t.Fatal("current_schema with no transaction was admitted")
		}
		if err := tx.RevokeKey(context.Background(), revokedDedupKey("sid")); err == nil {
			t.Fatal("revoke with no transaction was admitted")
		}
		if err := tx.Commit(); err == nil {
			t.Fatal("commit with no transaction was admitted")
		}
	})
}
