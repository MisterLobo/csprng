package audit

// Mocked-Transit contract test for TKT-126 Phase 2 (AC :227 Log signs+stores,
// :228 Verify validates, :229 tamper fails).
//
// Strategy: no live OpenBao, no live Postgres. A deterministic Ed25519 fake
// implements the transitSigner seam used by SQLAuditLogger, and an in-memory
// database/sql driver ("auditfake") implements the exact SQL surface Log and
// Verify use (single-tx INSERT audit_log RETURNING id/occurred_at + INSERT
// audit_log_outbox; SELECT audit_log by id). This proves the production Log
// and Verify code paths — canonical form, signing calls, dual INSERT, and
// verification — without infrastructure.
//
// A live-Transit round-trip skeleton (TestLiveTransitAuditRoundTrip, gated by
// TEST_LIVE_TRANSIT=1) covers the real tenant mount + tenant DB path when
// infra is available; it skips cleanly otherwise.

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	_ "github.com/uptrace/bun/driver/pgdriver"

	"github.com/csprng/core/internal/openbao"
)

// _ transitSigner is satisfied by the production client (compile-time pin so
// the seam never drifts from the real Transit surface).
var _ transitSigner = (*openbao.TransitClient)(nil)

var _ transitSigner = (*fakeTransitSigner)(nil)

// ---------------------------------------------------------------------------
// Fake Transit signer (deterministic Ed25519)
// ---------------------------------------------------------------------------

// fakeTransitSigner is a deterministic stand-in for
// openbao.TransitClient's audit-signing methods. Each instance owns a fixed
// Ed25519 key derived from a repeatable seed byte, so signatures are stable
// across runs and a different seed models the "wrong key" case. The kid
// mirrors the production "<slug>/audit-signing/v<N>" shape.
type fakeTransitSigner struct {
	mu          sync.Mutex
	priv        ed25519.PrivateKey
	pub         ed25519.PublicKey
	kidVersion  string
	signInputs  [][]byte
	signSlugs   []string
	verifyCalls int
}

func newFakeTransitSigner(seedByte byte) *fakeTransitSigner {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = seedByte + byte(i)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	return &fakeTransitSigner{priv: priv, pub: pub, kidVersion: "audit-signing/v1"}
}

func (f *fakeTransitSigner) SignAuditRecord(slug string, input []byte) (string, string, error) {
	cp := append([]byte(nil), input...)
	f.mu.Lock()
	f.signInputs = append(f.signInputs, cp)
	f.signSlugs = append(f.signSlugs, slug)
	f.mu.Unlock()
	return hex.EncodeToString(ed25519.Sign(f.priv, input)), slug + "/" + f.kidVersion, nil
}

func (f *fakeTransitSigner) VerifyAuditSignature(slug string, input []byte, signature string) (bool, error) {
	f.mu.Lock()
	f.verifyCalls++
	f.mu.Unlock()
	raw, err := hex.DecodeString(signature)
	if err != nil {
		return false, nil
	}
	return ed25519.Verify(f.pub, input, raw), nil
}

// ---------------------------------------------------------------------------
// Fake database/sql driver ("auditfake") with per-test isolated state
// ---------------------------------------------------------------------------

// INSERT INTO audit_log column order (must match logger.go insertRecord).
const (
	colVersion = iota
	colAction
	colActorType
	colActorID
	colActorIPHash
	colSessionID
	colResourceType
	colResourceID
	colOutcome
	colFailureReason
	colEnvelopeHash
	colRubricVersion
	colStage
	colMetadata
	colSignature
	colSignerKID
)

type fakeAuditRow struct {
	id         string
	occurredAt time.Time
	cols       []driver.Value // 16 values in INSERT/SELECT order
}

type fakeOutboxRow struct {
	auditLogID string
	tenantID   string
	eventType  string
	payload    []byte
}

type fakeAuditState struct {
	mu            sync.Mutex
	records       map[string]*fakeAuditRow
	outbox        []fakeOutboxRow
	begins        int
	commits       int
	rollbacks     int
	auditInserts  int
	outboxInserts int
}

func newFakeAuditState() *fakeAuditState {
	return &fakeAuditState{records: map[string]*fakeAuditRow{}}
}

var (
	fakeAuditMu     sync.Mutex
	fakeAuditStates = map[string]*fakeAuditState{}
)

const fakeAuditDriverName = "auditfake"

func init() {
	sql.Register(fakeAuditDriverName, &fakeAuditDriver{})
}

type fakeAuditDriver struct{}

func (d *fakeAuditDriver) Open(dsn string) (driver.Conn, error) {
	fakeAuditMu.Lock()
	defer fakeAuditMu.Unlock()
	st, ok := fakeAuditStates[dsn]
	if !ok {
		return nil, fmt.Errorf("auditfake: unknown DSN %q", dsn)
	}
	return &fakeAuditConn{state: st}, nil
}

// normalizeAuditValue converts SQLAuditLogger's arg types (string, *string,
// *uuid.UUID, uuid.UUID, json.RawMessage) into driver.Value. Typed-nil
// pointers become NULL.
func normalizeAuditValue(v driver.Value) driver.Value {
	switch t := v.(type) {
	case nil:
		return nil
	case *string:
		if t == nil {
			return nil
		}
		return *t
	case *uuid.UUID:
		if t == nil {
			return nil
		}
		return t.String()
	case uuid.UUID:
		return t.String()
	case json.RawMessage:
		if len(t) == 0 {
			return []byte(`{}`)
		}
		out := make([]byte, len(t))
		copy(out, t)
		return out
	default:
		if driver.IsValue(v) {
			return v
		}
		return fmt.Sprintf("%v", v)
	}
}

type fakeAuditConn struct {
	state *fakeAuditState
}

func (c *fakeAuditConn) Prepare(query string) (driver.Stmt, error) {
	return nil, fmt.Errorf("auditfake: Prepare not supported (use QueryerContext/ExecerContext)")
}

func (c *fakeAuditConn) Close() error { return nil }

func (c *fakeAuditConn) CheckNamedValue(nv *driver.NamedValue) error {
	nv.Value = normalizeAuditValue(nv.Value)
	return nil
}

func (c *fakeAuditConn) Begin() (driver.Tx, error) {
	c.state.mu.Lock()
	c.state.begins++
	c.state.mu.Unlock()
	return &fakeAuditTx{state: c.state}, nil
}

func (c *fakeAuditConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return c.Begin()
}

func namedValues(args []driver.NamedValue) []driver.Value {
	out := make([]driver.Value, len(args))
	for i, a := range args {
		out[i] = a.Value
	}
	return out
}

func (c *fakeAuditConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.state.query(query, namedValues(args))
}

func (c *fakeAuditConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.state.exec(query, namedValues(args))
}

type fakeAuditTx struct {
	state *fakeAuditState
}

func (t *fakeAuditTx) Commit() error {
	t.state.mu.Lock()
	t.state.commits++
	t.state.mu.Unlock()
	return nil
}

func (t *fakeAuditTx) Rollback() error {
	t.state.mu.Lock()
	t.state.rollbacks++
	t.state.mu.Unlock()
	return nil
}

func (s *fakeAuditState) query(query string, args []driver.Value) (driver.Rows, error) {
	q := strings.ToLower(query)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case strings.Contains(q, "insert into audit_log_outbox"):
		return nil, fmt.Errorf("auditfake: outbox INSERT must use Exec, got Query")
	case strings.Contains(q, "insert into audit_log"):
		if len(args) != 16 {
			return nil, fmt.Errorf("auditfake: audit_log INSERT want 16 args, got %d", len(args))
		}
		id := uuid.New().String()
		now := time.Now().UTC()
		cols := append([]driver.Value(nil), args...)
		s.records[id] = &fakeAuditRow{id: id, occurredAt: now, cols: cols}
		s.auditInserts++
		return &fakeAuditRows{
			columns: []string{"id", "occurred_at"},
			rows:    [][]driver.Value{{id, now}},
		}, nil
	case strings.Contains(q, "from audit_log"):
		if len(args) != 1 {
			return nil, fmt.Errorf("auditfake: audit_log SELECT want 1 arg, got %d", len(args))
		}
		id, _ := args[0].(string)
		row, ok := s.records[id]
		if !ok {
			return &fakeAuditRows{columns: selectColumns()}, nil
		}
		return &fakeAuditRows{
			columns: selectColumns(),
			rows:    [][]driver.Value{append([]driver.Value(nil), row.cols...)},
		}, nil
	default:
		return nil, fmt.Errorf("auditfake: unexpected query: %q", query)
	}
}

func selectColumns() []string {
	return []string{
		"version", "action", "actor_type", "actor_id", "actor_ip_hash", "session_id",
		"resource_type", "resource_id", "outcome", "failure_reason", "envelope_hash",
		"rubric_version", "stage", "metadata", "signature", "signer_kid",
	}
}

func (s *fakeAuditState) exec(query string, args []driver.Value) (driver.Result, error) {
	q := strings.ToLower(query)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !strings.Contains(q, "insert into audit_log_outbox") {
		return nil, fmt.Errorf("auditfake: unexpected exec: %q", query)
	}
	if len(args) != 4 {
		return nil, fmt.Errorf("auditfake: outbox INSERT want 4 args, got %d", len(args))
	}
	payload, _ := args[3].([]byte)
	s.outbox = append(s.outbox, fakeOutboxRow{
		auditLogID: stringOf(args[0]),
		tenantID:   stringOf(args[1]),
		eventType:  stringOf(args[2]),
		payload:    append([]byte(nil), payload...),
	})
	s.outboxInserts++
	return driver.RowsAffected(1), nil
}

func stringOf(v driver.Value) string {
	s, _ := v.(string)
	return s
}

type fakeAuditRows struct {
	columns []string
	rows    [][]driver.Value
	i       int
}

func (r *fakeAuditRows) Columns() []string { return r.columns }

func (r *fakeAuditRows) Close() error { return nil }

func (r *fakeAuditRows) Next(dest []driver.Value) error {
	if r.i >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.i])
	r.i++
	return nil
}

// openFakeAuditDB returns a *sql.DB backed by the auditfake driver with fresh
// isolated state for this test (keyed by t.Name()).
func openFakeAuditDB(t *testing.T) (*sql.DB, *fakeAuditState) {
	t.Helper()
	fakeAuditMu.Lock()
	if _, dup := fakeAuditStates[t.Name()]; dup {
		fakeAuditMu.Unlock()
		t.Fatalf("auditfake: state already registered for %q", t.Name())
	}
	st := newFakeAuditState()
	fakeAuditStates[t.Name()] = st
	fakeAuditMu.Unlock()
	db, err := sql.Open(fakeAuditDriverName, t.Name())
	if err != nil {
		t.Fatalf("sql.Open(auditfake): %v", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		t.Fatalf("db.Ping(auditfake): %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		fakeAuditMu.Lock()
		delete(fakeAuditStates, t.Name())
		fakeAuditMu.Unlock()
	})
	return db, st
}

// mutateRecord applies fn to the stored row for id (simulates tampering at
// rest, bypassing the signing path).
func mutateRecord(t *testing.T, st *fakeAuditState, id string, fn func(cols []driver.Value)) {
	t.Helper()
	st.mu.Lock()
	defer st.mu.Unlock()
	row, ok := st.records[id]
	if !ok {
		t.Fatalf("mutateRecord: no stored row for id %s", id)
	}
	fn(row.cols)
}

func onlyRecordID(t *testing.T, st *fakeAuditState) string {
	t.Helper()
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.records) != 1 {
		t.Fatalf("want exactly 1 stored record, got %d", len(st.records))
	}
	for id := range st.records {
		return id
	}
	return ""
}

// flipHexNibbles returns s with the last two hex chars replaced by a
// guaranteed-different value each (never a no-op).
func flipHexNibbles(s string) string {
	raw := []byte(s)
	for _, i := range []int{len(raw) - 1, len(raw) - 2} {
		if raw[i] == '0' {
			raw[i] = '1'
		} else {
			raw[i] = '0'
		}
	}
	return string(raw)
}

// ---------------------------------------------------------------------------
// Contract: Log signs (canonical form via Transit) and stores (single-tx
// dual INSERT into audit_log + audit_log_outbox)
// ---------------------------------------------------------------------------

func TestContract_LogSignsAndStoresDualInsert(t *testing.T) {
	ctx := context.Background()
	db, st := openFakeAuditDB(t)
	tr := newFakeTransitSigner(0x11)
	logger := &SQLAuditLogger{db: db, transit: tr, slug: "acme"}

	err := logger.Log(ctx, "booking_created",
		Actor{Type: ActorTypeUser, ID: "u_9f3k"},
		Resource{Type: "booking", ID: "b_xyz789"},
		WithMetadata(map[string]interface{}{"provider_id": "p_9f3k"}),
	)
	if err != nil {
		t.Fatalf("Log: %v", err)
	}

	// Transit was asked to sign exactly once, on the tenant mount.
	tr.mu.Lock()
	if len(tr.signInputs) != 1 {
		tr.mu.Unlock()
		t.Fatalf("sign calls = %d, want 1", len(tr.signInputs))
	}
	signedInput := append([]byte(nil), tr.signInputs[0]...)
	signSlug := tr.signSlugs[0]
	tr.mu.Unlock()
	if signSlug != "acme" {
		t.Errorf("sign slug = %q, want %q", signSlug, "acme")
	}

	// The signed bytes are the correct canonical form: expected fields
	// present, non-deterministic fields excluded.
	var canon map[string]interface{}
	if err := json.Unmarshal(signedInput, &canon); err != nil {
		t.Fatalf("signed input is not JSON: %v", err)
	}
	for _, want := range []string{"version", "action", "actor_type", "actor_id", "resource_type", "resource_id", "outcome", "metadata"} {
		if _, ok := canon[want]; !ok {
			t.Errorf("canonical form missing field %q", want)
		}
	}
	for _, forbidden := range []string{"id", "signature", "signer_kid", "occurred_at"} {
		if _, ok := canon[forbidden]; ok {
			t.Errorf("canonical form must NOT contain %q", forbidden)
		}
	}
	if canon["action"] != "booking_created" || canon["actor_id"] != "u_9f3k" {
		t.Errorf("canonical form action/actor = %v/%v, want booking_created/u_9f3k", canon["action"], canon["actor_id"])
	}
	md, _ := canon["metadata"].(map[string]interface{})
	if md["provider_id"] != "p_9f3k" {
		t.Errorf("canonical metadata = %v, want provider_id=p_9f3k", canon["metadata"])
	}

	// Single transaction, dual INSERT, clean commit.
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.begins != 1 {
		t.Errorf("begins = %d, want 1 (single tx)", st.begins)
	}
	if st.commits != 1 {
		t.Errorf("commits = %d, want 1", st.commits)
	}
	if st.rollbacks != 0 {
		t.Errorf("rollbacks = %d, want 0", st.rollbacks)
	}
	if st.auditInserts != 1 || st.outboxInserts != 1 {
		t.Fatalf("audit/outbox INSERTs = %d/%d, want 1/1", st.auditInserts, st.outboxInserts)
	}

	// Stored row carries the Transit signature + tenant-scoped kid.
	var stored *fakeAuditRow
	for _, row := range st.records {
		stored = row
	}
	if stored.cols[colAction] != "booking_created" {
		t.Errorf("stored action = %v, want booking_created", stored.cols[colAction])
	}
	sig, _ := stored.cols[colSignature].(string)
	kid, _ := stored.cols[colSignerKID].(string)
	if sig == "" {
		t.Error("stored signature is empty")
	}
	if kid != "acme/audit-signing/v1" {
		t.Errorf("stored signer_kid = %q, want acme/audit-signing/v1", kid)
	}

	// Outbox row references the same record on the right subject.
	ob := st.outbox[0]
	if ob.tenantID != "acme" {
		t.Errorf("outbox tenant_id = %q, want acme", ob.tenantID)
	}
	if ob.eventType != "audit.record_created" {
		t.Errorf("outbox event_type = %q, want audit.record_created", ob.eventType)
	}
	if ob.auditLogID == "" || ob.auditLogID != stored.id {
		t.Errorf("outbox audit_log_id = %q, want stored id %q", ob.auditLogID, stored.id)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(ob.payload, &payload); err != nil {
		t.Fatalf("outbox payload is not JSON: %v", err)
	}
	if payload["signature"] != sig || payload["signer_kid"] != kid {
		t.Error("outbox payload signature/kid mismatch stored row")
	}
	if payload["id"] != stored.id || payload["action"] != "booking_created" {
		t.Errorf("outbox payload id/action = %v/%v, want %s/booking_created", payload["id"], payload["action"], stored.id)
	}
}

// ---------------------------------------------------------------------------
// Contract: Verify validates signatures (AC :228)
// ---------------------------------------------------------------------------

func TestContract_VerifyRoundTrip(t *testing.T) {
	ctx := context.Background()
	db, st := openFakeAuditDB(t)
	tr := newFakeTransitSigner(0x22)
	logger := &SQLAuditLogger{db: db, transit: tr, slug: "acme"}

	sid := uuid.New()
	actorID := "u_9f3k"
	_ = actorID
	if err := logger.Log(ctx, "payout_initiated",
		Actor{Type: ActorTypeService, ID: "svc-billing"},
		Resource{Type: "payout", ID: "po_123"},
		WithMetadata(map[string]interface{}{"amount_cents": 5000}),
		WithSessionID(sid),
		WithOutcome("success"),
	); err != nil {
		t.Fatalf("Log: %v", err)
	}

	id, err := uuid.Parse(onlyRecordID(t, st))
	if err != nil {
		t.Fatalf("parse stored id: %v", err)
	}
	valid, err := logger.Verify(ctx, id)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !valid {
		t.Error("Verify = false for freshly logged record, want true")
	}

	// Unknown id is an error, not a silent false.
	valid, err = logger.Verify(ctx, uuid.New())
	if err == nil {
		t.Error("Verify(unknown id) should error")
	}
	if valid {
		t.Error("Verify(unknown id) should not return true")
	}
}

// ---------------------------------------------------------------------------
// Contract: tampered records fail verification (AC :229)
// ---------------------------------------------------------------------------

func TestContract_VerifyRejectsTampering(t *testing.T) {
	ctx := context.Background()

	setup := func(t *testing.T) (*SQLAuditLogger, *fakeAuditState, uuid.UUID) {
		t.Helper()
		db, st := openFakeAuditDB(t)
		tr := newFakeTransitSigner(0x33)
		logger := &SQLAuditLogger{db: db, transit: tr, slug: "acme"}
		if err := logger.Log(ctx, "booking_created",
			Actor{Type: ActorTypeUser, ID: "u_9f3k"},
			Resource{Type: "booking", ID: "b_xyz789"},
			WithMetadata(map[string]interface{}{"provider_id": "p_9f3k"}),
		); err != nil {
			t.Fatalf("Log: %v", err)
		}
		id, err := uuid.Parse(onlyRecordID(t, st))
		if err != nil {
			t.Fatalf("parse stored id: %v", err)
		}
		return logger, st, id
	}

	t.Run("mutated action", func(t *testing.T) {
		logger, st, id := setup(t)
		mutateRecord(t, st, id.String(), func(cols []driver.Value) {
			cols[colAction] = "booking_cancelled"
		})
		valid, err := logger.Verify(ctx, id)
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if valid {
			t.Error("mutated action should fail verification")
		}
	})

	t.Run("mutated metadata", func(t *testing.T) {
		logger, st, id := setup(t)
		mutateRecord(t, st, id.String(), func(cols []driver.Value) {
			cols[colMetadata] = []byte(`{"provider_id":"p_evil"}`)
		})
		valid, err := logger.Verify(ctx, id)
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if valid {
			t.Error("mutated metadata should fail verification")
		}
	})

	t.Run("mutated signature", func(t *testing.T) {
		logger, st, id := setup(t)
		mutateRecord(t, st, id.String(), func(cols []driver.Value) {
			sig, _ := cols[colSignature].(string)
			if len(sig) < 2 {
				t.Fatalf("stored signature too short: %q", sig)
			}
			cols[colSignature] = flipHexNibbles(sig)
		})
		valid, err := logger.Verify(ctx, id)
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if valid {
			t.Error("mutated signature should fail verification")
		}
	})
}

func TestContract_VerifyRejectsWrongKey(t *testing.T) {
	ctx := context.Background()
	db, st := openFakeAuditDB(t)
	signer := newFakeTransitSigner(0x44) // signs Log
	other := newFakeTransitSigner(0x45)  // verifies (different key)

	writer := &SQLAuditLogger{db: db, transit: signer, slug: "acme"}
	if err := writer.Log(ctx, "login",
		Actor{Type: ActorTypeUser, ID: "u_abc"},
		Resource{Type: "session", ID: "s_abc"},
	); err != nil {
		t.Fatalf("Log: %v", err)
	}
	id, err := uuid.Parse(onlyRecordID(t, st))
	if err != nil {
		t.Fatalf("parse stored id: %v", err)
	}

	reader := &SQLAuditLogger{db: db, transit: other, slug: "acme"}
	valid, err := reader.Verify(ctx, id)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if valid {
		t.Error("signature from another key should NOT verify")
	}
}

// ---------------------------------------------------------------------------
// Live-Transit integration skeleton (gated; skips cleanly without infra)
// ---------------------------------------------------------------------------

// TestLiveTransitAuditRoundTrip exercises the real production path — tenant
// Transit mount (<slug>/keys/audit-signing) plus a real tenant-scoped DB —
// and therefore requires live infrastructure. It runs only when
// TEST_LIVE_TRANSIT=1 (and never in short mode); otherwise it skips.
//
// Live prerequisites:
//   - OpenBao reachable at OPENBAO_ADDR with token OPENBAO_TOKEN
//   - OPENBAO_CACERT optionally carries the dev CA bundle path
//     (e.g. infrastructure/certs/dev-ca.crt); when set it is passed as
//     CACertPath, when empty/missing the system pool is used
//   - Tenant DB DSN in TEST_AUDIT_DB_DSN (pgx-parseable URL or kv, WITHOUT
//     its own search_path param: the handle below sets RuntimeParams
//     search_path to tenant_{slug} — which overrides any DSN-carried
//     search_path — so unqualified audit_log / audit_log_outbox resolve
//     to the tenant schema)
//   - Tenant slug in TEST_AUDIT_SLUG
func TestLiveTransitAuditRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode: live Transit round-trip requires OpenBao + tenant DB")
	}
	if os.Getenv("TEST_LIVE_TRANSIT") != "1" {
		t.Skip("TEST_LIVE_TRANSIT != 1: set to 1 with OPENBAO_ADDR, OPENBAO_TOKEN, TEST_AUDIT_DB_DSN, TEST_AUDIT_SLUG for a live run")
	}
	addr := os.Getenv("OPENBAO_ADDR")
	token := os.Getenv("OPENBAO_TOKEN")
	dsn := os.Getenv("TEST_AUDIT_DB_DSN")
	slug := os.Getenv("TEST_AUDIT_SLUG")
	if addr == "" || token == "" || dsn == "" || slug == "" {
		t.Skip("live mode requested but OPENBAO_ADDR/OPENBAO_TOKEN/TEST_AUDIT_DB_DSN/TEST_AUDIT_SLUG incomplete")
	}

	ctx := context.Background()
	tc, err := openbao.NewTransitClient(openbao.TransitClientConfig{Addr: addr, Token: token, CACertPath: os.Getenv("OPENBAO_CACERT")})
	if err != nil {
		t.Fatalf("NewTransitClient: %v", err)
	}
	if err := tc.EnsureAuditSigningKey(slug); err != nil {
		t.Fatalf("EnsureAuditSigningKey(%q): %v", slug, err)
	}

	// Tenant-scoped handle per the NewTenantDB precedent
	// (apps/core/internal/models/tenant.go): pgx stdlib with search_path
	// as a startup RuntimeParam — unlike search_path tricks, it cannot
	// be silently dropped. DSN must be pgx-parseable (URL or kv) and
	// must NOT carry its own search_path param (RuntimeParams overrides
	// it); the schema derives from the TEST_AUDIT_SLUG read above.
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("pgx.ParseConfig tenant DB DSN: %v", err)
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["search_path"] = "tenant_" + slug
	db := sql.OpenDB(stdlib.GetConnector(*cfg))
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping tenant DB: %v", err)
	}

	logger, err := NewSQLAuditLogger(db, tc, slug)
	if err != nil {
		t.Fatalf("NewSQLAuditLogger: %v", err)
	}

	action := "live_probe_" + uuid.NewString()[:8]
	if err := logger.Log(ctx, action,
		Actor{Type: ActorTypeService, ID: "live-probe"},
		Resource{Type: "probe", ID: "live-1"},
		WithMetadata(map[string]interface{}{"live": true}),
	); err != nil {
		t.Fatalf("Log (live): %v", err)
	}

	var id uuid.UUID
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM audit_log WHERE action = $1 ORDER BY occurred_at DESC LIMIT 1`, action,
	).Scan(&id); err != nil {
		t.Fatalf("lookup live record id: %v", err)
	}

	valid, err := logger.Verify(ctx, id)
	if err != nil {
		t.Fatalf("Verify (live): %v", err)
	}
	if !valid {
		t.Fatal("Verify (live) = false for freshly logged record, want true")
	}

	// Tamper at rest: production Verify must reject the mutated row.
	if _, err := db.ExecContext(ctx,
		`UPDATE audit_log SET action = $1 WHERE id = $2`, "tampered_live_probe", id,
	); err != nil {
		t.Fatalf("tamper UPDATE (live): %v", err)
	}
	valid, err = logger.Verify(ctx, id)
	if err != nil {
		t.Fatalf("Verify(tampered, live): %v", err)
	}
	if valid {
		t.Error("Verify(tampered, live) = true, want false")
	}
}
