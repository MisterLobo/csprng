package server

// TKT-416b / ADR-017b D4-D6, D8: the Core-only writer and the ruled
// session.* JetStream bridge.
//
// This lane is the durable half of remembered-session continuity. Core's
// AuthService is the sole writer of revocation state; the Gateway remains
// proxy-only. Replicated state is a cache with a durable backing in the
// tenant schema — never a second source of truth for identity. A store
// error denies, and a replica that cannot confirm its view denies rather
// than admitting the request.
//
// The wire contract is closed: stream SESSION, filter session.>, durable
// session-revocation-core, explicit ack only after the handler has applied
// the event, MaxDeliver 3, and no dead-letter side channel. A malformed
// subject, an unknown event, or a tenant mismatch is ack-dropped without a
// retry loop. The tenant slug is resolved server-side from a validated
// tenant row keyed by the tenant id — never from a message field, a
// header, or a caller string.
//
// Boot posture (house criterion D, two running modes): the hermetic mode
// injects a fake store, a fake family tracker, a fake NATS client and fake
// barriers — the suite needs no DSN, no NATS and no venue. The production
// mode dials the configured NATS endpoint and opens real tenant-schema
// handles from the loaded DSN through the same Bun pattern the live-session
// lane uses; missing DSN, subject namespace or signing configuration
// refuses boot in production and warn-and-skips elsewhere. The in-memory
// fake refuses to boot when the environment is production. Production
// construction, the fail-closed statement order and a no-infra boot are
// exercised hermetically by TestSessionBridgeProdWiringBootsWithFakeNATS.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
)

const (
	// The ruled wire contract. These are the single source of the names;
	// no caller builds them from pieces.
	sessionStreamName   = "SESSION"
	sessionStreamFilter = "session.>"
	sessionConsumerName = "session-revocation-core"
	sessionSubjectRoot  = "session."

	// subjectTenantSegment is pinned for the consumer: a subject is
	// session.<tenant-slug>.<event_type>, and index 1 is the ONLY place
	// the slug is read from. Index 2 is the closed event vocabulary.
	subjectTenantSegment = 1
	subjectEventSegment  = 2
	subjectSegmentCount  = 3

	// The reserved literal cannot be a tenant slug: it names the
	// platform lane and must never be impersonated by a tenant event.
	reservedSessionSlug = "platform"

	// The only two event types on this stream.
	sessionEventRevoked   = "revoked"
	sessionEventRefreshed = "refreshed"

	// sessionSubjectEnv is the configuration carrier for the ruled subject
	// namespace. Empty is a boot refusal, never a fail-open default.
	sessionSubjectEnv = "CSPRNG_SESSION_SUBJECT"
)

// sessionSlugPattern is the validating carrier for the slug segment.
var sessionSlugPattern = regexp.MustCompile(`^[a-z0-9-]+$`)

// errSessionRefused is the single generic refusal. It carries no token,
// credential, account value, IP, user agent, or tenant identifier.
var errSessionRefused = errors.New("session: refused")

// SessionStoreConfig is the boot-time configuration triple. All three
// carriers are required; a missing one refuses boot rather than inheriting
// a fail-open default. SigningConfigured is a boolean capability, never a
// secret value — no key material lives in this process's configuration
// struct or logs.
type SessionStoreConfig struct {
	DatabaseURL       string
	SubjectNamespace  string
	SigningConfigured bool
}

func validateSessionStoreConfig(cfg SessionStoreConfig) error {
	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		return errSessionRefused
	}
	if strings.TrimSpace(cfg.SubjectNamespace) == "" {
		return errSessionRefused
	}
	if !cfg.SigningConfigured {
		return errSessionRefused
	}
	return nil
}

// SessionReplicaView is a replica's answer for one dedup key. Confirmed
// is the replication guarantee; Revoked is the denylist bit. An
// unconfirmed view denies even when the bit is clear.
type SessionReplicaView struct {
	Confirmed bool
	Revoked   bool
}

// SessionRevocationStore is the store seam. The in-memory fake is the
// hermetic default; the Postgres adapter is the production writer. There
// is deliberately no duration or propagation value in this interface.
type SessionRevocationStore interface {
	Revoke(ctx context.Context, scope, key string) error
	View(ctx context.Context, scope, key string) (SessionReplicaView, error)
	RecordEvent(ctx context.Context, scope, key string) error
}

// Dedup keys are derived from the opaque identifiers only. One revoke
// cancels every token in the session; one refresh nonce is single-use.
func revokedDedupKey(sid string) string   { return "revoked:" + sid }
func refreshedDedupKey(jti string) string { return "refreshed:" + jti }

func validSessionEvent(eventType string) bool {
	switch eventType {
	case sessionEventRevoked, sessionEventRefreshed:
		return true
	default:
		return false
	}
}

func validSessionSlug(slug string) bool {
	if slug == "" || slug == reservedSessionSlug {
		return false
	}
	if strings.ContainsAny(slug, ".*>") {
		return false
	}
	return sessionSlugPattern.MatchString(slug)
}

// The validated-row seam is a package-level directory set at boot. A nil
// directory fails closed: no caller string can stand in for the row.
var sessionDirectory = struct {
	mu  sync.RWMutex
	dir authz.TenantDirectory
}{}

func setSessionDirectory(dir authz.TenantDirectory) {
	sessionDirectory.mu.Lock()
	sessionDirectory.dir = dir
	sessionDirectory.mu.Unlock()
}

func currentSessionDirectory() authz.TenantDirectory {
	sessionDirectory.mu.RLock()
	defer sessionDirectory.mu.RUnlock()
	return sessionDirectory.dir
}

// SubjectFor resolves the tenant slug from the validated tenant row keyed
// by tenantID and returns the ruled namespace prefix
// `session.<tenant-slug>`. The caller appends only a member of the closed
// event vocabulary through sessionSubjectForEvent. The row is validated by
// the F3 id-keyed resolver (active status, row-id agreement and the
// slug/schema cross-check), and the slug is validated again here before it
// is allowed on the wire. No message field, header or caller-supplied slug
// reaches this function.
func SubjectFor(tenantID string) (string, error) {
	id, err := uuid.Parse(strings.TrimSpace(tenantID))
	if err != nil {
		return "", errSessionRefused
	}
	ch, err := authz.ResolveTenantChannelByID(context.Background(), currentSessionDirectory(), id)
	if err != nil || ch.IsZero() || !validSessionSlug(ch.Slug) {
		// Generic refusal only: never log the id, the slug or a token.
		return "", errSessionRefused
	}
	return sessionSubjectRoot + ch.Slug, nil
}

func sessionSubjectForEvent(tenantID, eventType string) (string, error) {
	if !validSessionEvent(eventType) {
		return "", errSessionRefused
	}
	prefix, err := SubjectFor(tenantID)
	if err != nil {
		return "", err
	}
	return prefix + "." + eventType, nil
}

// sessionAdmits is the admission half of error-deny and
// replica-unconfirmed-deny. Any store error, any unconfirmed replica view,
// or a nil store denies. A confirmed view with the denylist bit set denies;
// a confirmed view without it admits.
func sessionAdmits(ctx context.Context, store SessionRevocationStore, scope, sid string) bool {
	if store == nil || strings.TrimSpace(sid) == "" {
		return false
	}
	view, err := store.View(ctx, scope, revokedDedupKey(sid))
	if err != nil || !view.Confirmed {
		return false
	}
	return !view.Revoked
}

// ---------------------------------------------------------------------------
// In-memory fake (hermetic mode)
// ---------------------------------------------------------------------------

type memorySessionStore struct {
	mu        sync.Mutex
	keys      map[string]map[string]bool
	confirmed bool
	fail      error
}

func newMemorySessionStore() *memorySessionStore {
	return &memorySessionStore{
		keys:      make(map[string]map[string]bool),
		confirmed: true,
	}
}

// NewMemorySessionStore is the explicit dev/test opt-in. A production
// environment is refused: an in-memory denylist silently serving prod
// traffic is a data-loss incident, not a convenience.
func NewMemorySessionStore(environment string) (SessionRevocationStore, error) {
	if isProductionEnvironment(environment) {
		return nil, errSessionRefused
	}
	return newMemorySessionStore(), nil
}

func (s *memorySessionStore) set(scope, key string, value bool) {
	if s.keys[scope] == nil {
		s.keys[scope] = make(map[string]bool)
	}
	s.keys[scope][key] = value
}

func (s *memorySessionStore) Revoke(_ context.Context, scope, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.set(scope, key, true)
	return nil
}

func (s *memorySessionStore) View(_ context.Context, scope, key string) (SessionReplicaView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return SessionReplicaView{}, s.fail
	}
	return SessionReplicaView{Confirmed: s.confirmed, Revoked: s.keys[scope][key]}, nil
}

func (s *memorySessionStore) RecordEvent(_ context.Context, scope, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.set(scope, key, true)
	return nil
}

// ---------------------------------------------------------------------------
// Tenant-scoped Postgres write path
// ---------------------------------------------------------------------------

// sessionTenantTx is the narrow SQL surface of one tenant transaction.
// No method takes a caller-supplied tenant value: the schema comes from
// the F3-resolved channel only.
type sessionTenantTx interface {
	SetSearchPath(ctx context.Context, schema string) error
	CurrentSchema(ctx context.Context) (string, error)
	RevokeKey(ctx context.Context, key string) error
}

// validSessionDedupKey pins the closed key vocabulary at the real store
// seam. Any other shape is refused before a handle is opened.
func validSessionDedupKey(key string) bool {
	for _, prefix := range []string{"revoked:", "refreshed:"} {
		if strings.HasPrefix(key, prefix) && len(key) > len(prefix) {
			return true
		}
	}
	return false
}

// pgSessionStore is the production SessionRevocationStore. Every operation
// opens a fresh schema-scoped Bun handle from the configured DSN through
// models.NewSchemaScopedDB — the same tenant-handle pattern as
// live_session_trigger.go. The schema is always the F3-resolved tenant
// channel's own schema, never a caller value, and a handle is closed on
// every path. No DSN, driver cause or key value reaches a log.
//
// Confirmed means one successful read of the durable tenant ledger; a read
// error or an unconfirmed view denies (sessionAdmits). Real multi-replica
// mirroring is the fake-proven contract in AC13; wiring a replica DSN is a
// named follow-up, not a silent assumption that a single node is a cluster.
type pgSessionStore struct {
	dsn        string
	openTenant func(string, string) (*bun.DB, error)
}

func newPgSessionStore(dsn string) *pgSessionStore {
	return &pgSessionStore{dsn: dsn, openTenant: models.NewSchemaScopedDB}
}

func (s *pgSessionStore) tenant(ctx context.Context, scope string, apply func(*bun.DB) error) error {
	if s == nil || strings.TrimSpace(scope) == "" {
		return errSessionRefused
	}
	open := s.openTenant
	if open == nil {
		open = models.NewSchemaScopedDB
	}
	db, err := open(s.dsn, scope)
	if err != nil {
		return errSessionRefused
	}
	defer func() { _ = db.Close() }()
	return apply(db)
}

func (s *pgSessionStore) put(ctx context.Context, scope, key string) error {
	if !validSessionDedupKey(key) {
		return errSessionRefused
	}
	return s.tenant(ctx, scope, func(db *bun.DB) error {
		_, err := db.NewInsert().Model(&models.AuthSessionDedup{Key: key}).
			On("CONFLICT (key) DO NOTHING").Exec(ctx)
		if err != nil {
			return errSessionRefused
		}
		return nil
	})
}

func (s *pgSessionStore) Revoke(ctx context.Context, scope, key string) error {
	return s.put(ctx, scope, key)
}

func (s *pgSessionStore) RecordEvent(ctx context.Context, scope, key string) error {
	return s.put(ctx, scope, key)
}

func (s *pgSessionStore) View(ctx context.Context, scope, key string) (SessionReplicaView, error) {
	if !validSessionDedupKey(key) {
		return SessionReplicaView{}, errSessionRefused
	}
	var row models.AuthSessionDedup
	err := s.tenant(ctx, scope, func(db *bun.DB) error {
		return db.NewSelect().Model(&row).Column("key").Where("key = ?", key).Scan(ctx)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return SessionReplicaView{Confirmed: true}, nil
	}
	if err != nil {
		return SessionReplicaView{}, errSessionRefused
	}
	return SessionReplicaView{Confirmed: true, Revoked: true}, nil
}

// pgSessionTenantTx is the production sessionTenantTx. Each instance owns
// exactly one tenant handle and one transaction: SetSearchPath is the
// first statement (it opens the schema-scoped handle and begins the tx),
// CurrentSchema verifies the resolved channel, and RevokeKey writes only
// after that verification. Any mismatch or error closes the handle and
// denies before the write. The caller commits through the bound Commit.
type pgSessionTenantTx struct {
	dsn        string
	openTenant func(string, string) (*bun.DB, error)
	db         *bun.DB
	tx         bun.Tx
}

func newPgSessionTenantTx(dsn string) *pgSessionTenantTx {
	return &pgSessionTenantTx{dsn: dsn, openTenant: models.NewSchemaScopedDB}
}

func (t *pgSessionTenantTx) SetSearchPath(ctx context.Context, schema string) error {
	if t == nil || strings.TrimSpace(schema) == "" {
		return errSessionRefused
	}
	open := t.openTenant
	if open == nil {
		open = models.NewSchemaScopedDB
	}
	db, err := open(t.dsn, schema)
	if err != nil {
		return errSessionRefused
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		_ = db.Close()
		return errSessionRefused
	}
	// FIRST statement in the transaction, before any tenant query.
	if _, err := tx.ExecContext(ctx, "SET LOCAL search_path TO "+quoteIdentSafe(schema)); err != nil {
		_ = tx.Rollback()
		_ = db.Close()
		return errSessionRefused
	}
	t.db, t.tx = db, tx
	return nil
}

// hasTx reports whether this instance still owns an open transaction.
// bun.Tx is a struct wrapping *sql.Tx, so the embedded pointer is the
// zero-value check — not a nil comparison on the struct itself.
func (t *pgSessionTenantTx) hasTx() bool { return t != nil && t.tx.Tx != nil }

func (t *pgSessionTenantTx) CurrentSchema(ctx context.Context) (string, error) {
	if !t.hasTx() {
		return "", errSessionRefused
	}
	var got string
	if err := t.tx.NewRaw(`SELECT current_schema()`).Scan(ctx, &got); err != nil {
		_ = t.Close()
		return "", errSessionRefused
	}
	return got, nil
}

func (t *pgSessionTenantTx) RevokeKey(ctx context.Context, key string) error {
	if !t.hasTx() || !validSessionDedupKey(key) {
		return errSessionRefused
	}
	_, err := t.tx.NewInsert().Model(&models.AuthSessionDedup{Key: key}).
		On("CONFLICT (key) DO NOTHING").Exec(ctx)
	if err != nil {
		_ = t.Close()
		return errSessionRefused
	}
	return nil
}

func (t *pgSessionTenantTx) Commit() error {
	if !t.hasTx() {
		return errSessionRefused
	}
	committed := t.tx
	t.tx = bun.Tx{}
	if err := committed.Commit(); err != nil {
		_ = t.Close()
		return errSessionRefused
	}
	if t.db != nil {
		_ = t.db.Close()
		t.db = nil
	}
	return nil
}

func (t *pgSessionTenantTx) Close() error {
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

// writeSessionRevoke applies the fixed, fail-closed order shared with the
// live-session relay: SET LOCAL search_path FIRST, then current_schema()
// verified against the resolved channel, then — and only then — the
// denylist write. A zero channel, a mismatch, or any error denies before a
// byte reaches any schema.
func writeSessionRevoke(ctx context.Context, tx sessionTenantTx, ch authz.TenantChannel, sid string) error {
	if tx == nil || ch.IsZero() || strings.TrimSpace(sid) == "" {
		return errSessionRefused
	}
	if err := tx.SetSearchPath(ctx, ch.Schema); err != nil {
		return fmt.Errorf("%w: set search_path", errSessionRefused)
	}
	got, err := tx.CurrentSchema(ctx)
	if err != nil || got != ch.Schema {
		return fmt.Errorf("%w: current_schema mismatch", errSessionRefused)
	}
	if err := tx.RevokeKey(ctx, revokedDedupKey(sid)); err != nil {
		return fmt.Errorf("%w: revoke write", errSessionRefused)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Core-only writer
// ---------------------------------------------------------------------------

// sessionWriter is the narrow capability the AuthService owns. A proxy
// never holds it: the Gateway forwards a request and cannot write
// revocation state.
type sessionWriter interface {
	revokeSession(ctx context.Context, deps sessionBridgeDeps, tenantID, sid string) error
}

var _ sessionWriter = (*AuthService)(nil)

// revokeSession is the Core auth/session service's write entry point. It
// resolves the tenant channel server-side, writes through the verified
// tenant transaction, and — after that transaction commits — publishes one
// event per family member through publishFamilyRevocation. The durable
// adapter supplies commit as the transaction's own commit acknowledgement.
func (s *AuthService) revokeSession(ctx context.Context, deps sessionBridgeDeps, tenantID, sid string) error {
	if s == nil {
		return errSessionRefused
	}
	if deps.newWriteTx != nil {
		tx, commit, err := deps.newWriteTx()
		if err != nil {
			return errSessionRefused
		}
		// One transaction and one bound commit for this revoke only.
		deps.tx, deps.commit = tx, commit
	}
	if deps.tx == nil {
		return errSessionRefused
	}
	ch, err := resolveSessionTenantChannel(ctx, deps, tenantID)
	if err != nil {
		return errSessionRefused
	}
	if err := writeSessionRevoke(ctx, deps.tx, ch, sid); err != nil {
		return err
	}
	family := deps.families.FamilyOf(sid)
	if family == "" {
		return nil
	}
	return publishFamilyRevocation(ctx, deps, tenantID, family)
}

// ---------------------------------------------------------------------------
// Wire consumption
// ---------------------------------------------------------------------------

// sessionMessage is the narrow NATS message surface used by the consumer.
// It deliberately has no negative-ack method: malformed and mismatched
// records are ack-dropped, never redelivered.
type sessionMessage interface {
	Subject() string
	Data() []byte
	Ack() error
}

// natsSessionMessage adapts the NATS client's variadic ack to the narrow
// consumer seam. The adapter is the only place that touches the client.
type natsSessionMessage struct{ msg *nats.Msg }

func (m natsSessionMessage) Subject() string { return m.msg.Subject }
func (m natsSessionMessage) Data() []byte    { return m.msg.Data }
func (m natsSessionMessage) Ack() error      { return m.msg.Ack() }

type sessionEventPayload struct {
	TenantID  string `json:"tenant_id"`
	SID       string `json:"sid"`
	JTI       string `json:"jti"`
	FamilyID  string `json:"refresh_family_id"`
	EventType string `json:"event_type"`
}

func resolveSessionTenantChannel(ctx context.Context, deps sessionBridgeDeps, tenantID string) (authz.TenantChannel, error) {
	id, err := uuid.Parse(strings.TrimSpace(tenantID))
	if err != nil {
		return authz.TenantChannel{}, errSessionRefused
	}
	if deps.resolve != nil {
		return deps.resolve(ctx, id)
	}
	dir := deps.directory
	if dir == nil {
		dir = currentSessionDirectory()
	}
	return authz.ResolveTenantChannelByID(ctx, dir, id)
}

// consumeSessionMessage applies one event and acks it only after the
// handler has applied it. Handler errors leave the message unacked so
// JetStream can redeliver within MaxDeliver; malformed subjects, unknown
// events, bad payloads and tenant mismatches are ack-dropped with no
// retry loop and no side channel.
func consumeSessionMessage(ctx context.Context, deps sessionBridgeDeps, msg sessionMessage) {
	if msg == nil {
		return
	}
	parts := strings.Split(msg.Subject(), ".")
	if len(parts) != subjectSegmentCount || parts[0] != "session" ||
		!validSessionSlug(parts[subjectTenantSegment]) ||
		!validSessionEvent(parts[subjectEventSegment]) {
		_ = msg.Ack()
		return
	}
	var payload sessionEventPayload
	if len(msg.Data()) == 0 || json.Unmarshal(msg.Data(), &payload) != nil {
		_ = msg.Ack()
		return
	}
	if payload.EventType != parts[subjectEventSegment] {
		_ = msg.Ack()
		return
	}
	ch, err := resolveSessionTenantChannel(ctx, deps, payload.TenantID)
	if err != nil || ch.IsZero() || !validSessionSlug(ch.Slug) || ch.Slug != parts[subjectTenantSegment] {
		_ = msg.Ack()
		return
	}
	if deps.store == nil {
		return
	}
	switch payload.EventType {
	case sessionEventRevoked:
		if strings.TrimSpace(payload.SID) == "" {
			_ = msg.Ack()
			return
		}
		if err := deps.store.Revoke(ctx, ch.Schema, revokedDedupKey(payload.SID)); err != nil {
			return
		}
	case sessionEventRefreshed:
		if strings.TrimSpace(payload.JTI) == "" {
			_ = msg.Ack()
			return
		}
		if err := deps.store.RecordEvent(ctx, ch.Schema, refreshedDedupKey(payload.JTI)); err != nil {
			return
		}
	}
	_ = msg.Ack()
}

// ---------------------------------------------------------------------------
// Committed family fan-out
// ---------------------------------------------------------------------------

// publishFamilyRevocation emits N separate per-sid revoked events from
// committed family state — never one aggregate message and never a
// wildcard subject. commit is the transaction's own acknowledgement; the
// family is read only after it succeeds, so a rolled-back revoke cannot
// fan out phantom sessions.
func publishFamilyRevocation(ctx context.Context, deps sessionBridgeDeps, tenantID, familyID string) error {
	if deps.families == nil || deps.publish == nil || strings.TrimSpace(familyID) == "" {
		return errSessionRefused
	}
	if deps.commit != nil {
		if err := deps.commit(); err != nil {
			return err
		}
	}
	ch, err := resolveSessionTenantChannel(ctx, deps, tenantID)
	if err != nil {
		return err
	}
	for _, sid := range deps.families.Members(familyID) {
		if strings.TrimSpace(sid) == "" {
			continue
		}
		subject, err := sessionSubjectForEvent(ch.TenantID.String(), sessionEventRevoked)
		if err != nil {
			return err
		}
		body, err := json.Marshal(sessionEventPayload{
			TenantID:  ch.TenantID.String(),
			SID:       sid,
			FamilyID:  familyID,
			EventType: sessionEventRevoked,
		})
		if err != nil {
			return err
		}
		if err := deps.publish(ctx, subject, revokedDedupKey(sid), body); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Stream / consumer contract and boot wiring
// ---------------------------------------------------------------------------

func sessionStreamConfig() *nats.StreamConfig {
	return &nats.StreamConfig{
		Name:      sessionStreamName,
		Subjects:  []string{"session.>"},
		Storage:   nats.FileStorage,
		Retention: nats.LimitsPolicy,
		Discard:   nats.DiscardOld,
	}
}

func sessionConsumerConfig() *nats.ConsumerConfig {
	return &nats.ConsumerConfig{
		Durable:       sessionConsumerName,
		Description:   "Session revocation consumer (TKT-416b)",
		AckPolicy:     nats.AckExplicitPolicy,
		DeliverPolicy: nats.DeliverAllPolicy,

		// The ruled rebound is MaxDeliver: 3 — malformed records are
		// ack-dropped, so only handler failures ever consume a retry.
		MaxDeliver: 3,
	}
}

// sessionNATSOptions mirrors the provider lane's dev-CA trust: NATS_TLS_CA
// when set, else the dev CA when present. No certificate value lives here.
func sessionNATSOptions() []nats.Option {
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

// sessionBridgeDeps is the seam set filled by production wiring and
// replaced wholesale by hermetic tests. No `if env == dev` branch appears
// in the logic: prod mode injects real adapters, test mode injects fakes.
type sessionBridgeDeps struct {
	store     SessionRevocationStore
	families  authz.RefreshFamilyStore
	directory authz.TenantDirectory
	tx        sessionTenantTx
	resolve   func(context.Context, uuid.UUID) (authz.TenantChannel, error)
	publish   func(context.Context, string, string, []byte) error
	commit    func() error
	// newWriteTx hands out one fresh tenant transaction and its bound
	// commit per revoke. Production sets it so concurrent revokes cannot
	// interleave on one handle; hermetic tests leave it nil and inject tx.
	newWriteTx func() (sessionTenantTx, func() error, error)
	// The remaining fields are hermetic seams. Production leaves them nil
	// so the real NATS client and stream/consumer operations run; the
	// no-infra boot proof injects all four and dials nothing.
	client         relay.NATSClient
	ensureStream   func(nats.JetStreamContext, *nats.StreamConfig) error
	ensureConsumer func(nats.JetStreamContext, string, *nats.ConsumerConfig) error
	runConsumer    func(context.Context, nats.JetStreamContext, string, sessionBridgeDeps) error
}

// sessionPublisher is the production fan-out carrier: an opaque dedup key
// rides Nats-Msg-Id so JetStream's bounded dedup window cannot double-apply
// a rotation. No token, subject or account value is placed on the wire.
func sessionPublisher(client relay.NATSClient) func(context.Context, string, string, []byte) error {
	return func(_ context.Context, subject, key string, body []byte) error {
		if client == nil {
			return errSessionRefused
		}
		msg := nats.NewMsg(subject)
		msg.Data = body
		msg.Header.Set("Nats-Msg-Id", key)
		_, err := client.PublishMsg(msg)
		return err
	}
}

// sessionBridgeDepsForRun is the production construction called beside
// the sibling lanes in RunWithDeps. It fills only parent-supplied values;
// injected seams win, so hermetic tests can build the same shape with an
// unreachable DSN and never open a connection.
func sessionBridgeDepsForRun(cfg *config.Config, tenantDir authz.TenantDirectory, families authz.RefreshFamilyStore, inject sessionBridgeDeps) sessionBridgeDeps {
	if inject.directory == nil {
		inject.directory = tenantDir
	}
	if inject.families == nil {
		inject.families = families
	}
	if cfg != nil && strings.TrimSpace(cfg.DatabaseURL) != "" {
		dsn := cfg.DatabaseURL
		if inject.store == nil {
			inject.store = newPgSessionStore(dsn)
		}
		if inject.newWriteTx == nil {
			inject.newWriteTx = func() (sessionTenantTx, func() error, error) {
				tx := newPgSessionTenantTx(dsn)
				return tx, tx.Commit, nil
			}
		}
	}
	return inject
}

// startSessionBridge mirrors the provider and live-session lanes: the
// stream and durable consumer are ensured, the consumer is registered
// beside the other lanes from RunWithDeps, and the stop func closes the
// same NATS connection. It is called with the shared deps pointer so the
// live publish carrier reaches Core's writer after a successful boot.
// The DSN/subject/signing triple is checked before any connection is
// dialed. Production refusal is fatal; other venues warn-and-skip.
// Hermetic callers inject client/ensureStream/ensureConsumer/runConsumer
// and dial nothing; production leaves all four nil.
func startSessionBridge(ctx context.Context, cfg *config.Config, auth *AuthService, deps *sessionBridgeDeps) func() {
	noop := func() {}
	if deps == nil || cfg == nil {
		log.Warn("server: session relay+consumer skipped (no config)")
		return noop
	}
	d := *deps
	production := isProductionEnvironment(cfg.Env)
	signing := auth != nil && (len(auth.Mint.Secret) > 0 || len(auth.Mint.Keys) > 0 || auth.Mint.Transit != nil)
	bootCfg := SessionStoreConfig{
		DatabaseURL:       cfg.DatabaseURL,
		SubjectNamespace:  config.GetEnv(sessionSubjectEnv, ""),
		SigningConfigured: signing,
	}
	if err := validateSessionStoreConfig(bootCfg); err != nil {
		if production {
			log.Fatal("server: session boot refused", zap.Error(err))
			return noop
		}
		log.Warn("server: session relay+consumer skipped (boot configuration incomplete)")
		return noop
	}
	if d.directory != nil {
		setSessionDirectory(d.directory)
	}
	if d.client == nil {
		dialed, err := relay.NewNATSClient(cfg.NATSURL, sessionNATSOptions()...)
		if err != nil {
			log.Warn("server: session relay+consumer skipped (NATS unreachable)")
			return noop
		}
		d.client = dialed
	}
	js, err := d.client.JetStream()
	if err != nil {
		d.client.Close()
		log.Warn("server: session relay+consumer skipped (JetStream unavailable)")
		return noop
	}
	ensureStream := d.ensureStream
	if ensureStream == nil {
		ensureStream = relay.EnsureStream
	}
	if err := ensureStream(js, sessionStreamConfig()); err != nil {
		d.client.Close()
		log.Warn("server: session relay+consumer skipped (stream ensure failed)")
		return noop
	}
	ensureConsumer := d.ensureConsumer
	if ensureConsumer == nil {
		ensureConsumer = func(js nats.JetStreamContext, stream string, ccfg *nats.ConsumerConfig) error {
			if _, err := js.AddConsumer(stream, ccfg); err != nil {
				_, err = js.UpdateConsumer(stream, ccfg)
				return err
			}
			return nil
		}
	}
	if err := ensureConsumer(js, sessionStreamName, sessionConsumerConfig()); err != nil {
		d.client.Close()
		log.Warn("server: session relay+consumer skipped (consumer ensure failed)")
		return noop
	}
	runConsumer := d.runConsumer
	if runConsumer == nil {
		runConsumer = func(ctx context.Context, js nats.JetStreamContext, filter string, deps sessionBridgeDeps) error {
			_, err := js.Subscribe(filter, func(msg *nats.Msg) {
				consumeSessionMessage(ctx, deps, natsSessionMessage{msg: msg})
			}, nats.Durable(sessionConsumerName), nats.BindStream(sessionStreamName), nats.ManualAck())
			return err
		}
	}
	if d.publish == nil {
		d.publish = sessionPublisher(d.client)
	}
	// Publish the live seams back so Core's writer uses the same NATS
	// connection after a successful boot. A failed boot leaves them nil.
	*deps = d
	log.Info("server: session relay+consumer starting",
		zap.String("consumer", sessionConsumerName),
		zap.String("stream", sessionStreamName))
	if err := runConsumer(ctx, js, sessionStreamFilter, d); err != nil {
		d.client.Close()
		log.Warn("server: session relay+consumer stopped", zap.Error(err))
		return noop
	}
	client := d.client
	return func() { client.Close() }
}
