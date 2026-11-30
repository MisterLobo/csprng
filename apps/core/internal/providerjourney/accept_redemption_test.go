package providerjourney

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// acceptFakeStore is a hermetic database/sql driver standing in for
// the tenant schema's provider_redemption_tokens table. It
// understands exactly the two statements BunRedemptionTokenStore
// issues (token-hash SELECT, guarded consume UPDATE) so the
// AcceptRedemption handler runs end to end with no infra.
type acceptFakeStore struct {
	mu     sync.Mutex
	tokens map[string]*acceptFakeToken
}

type acceptFakeToken struct {
	submissionKey string
	emailLookup   string
	tokenHash     string
	expiresAt     time.Time
	consumedAt    *time.Time
}

type acceptFakeDriver struct{ store *acceptFakeStore }

func (d acceptFakeDriver) Open(string) (driver.Conn, error) {
	return &acceptFakeConn{store: d.store}, nil
}
func (d acceptFakeDriver) Connect(context.Context) (driver.Conn, error) {
	return &acceptFakeConn{store: d.store}, nil
}
func (d acceptFakeDriver) Driver() driver.Driver { return d }

type acceptFakeConn struct{ store *acceptFakeStore }

func (c *acceptFakeConn) Prepare(query string) (driver.Stmt, error) {
	return &acceptFakeStmt{store: c.store, query: query}, nil
}
func (c *acceptFakeConn) Close() error { return nil }
func (c *acceptFakeConn) Begin() (driver.Tx, error) {
	return acceptFakeTx{}, nil
}
func (c *acceptFakeConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return acceptFakeTx{}, nil
}

type acceptFakeTx struct{}

func (acceptFakeTx) Commit() error   { return nil }
func (acceptFakeTx) Rollback() error { return nil }

type acceptFakeStmt struct {
	store *acceptFakeStore
	query string
}

func (s *acceptFakeStmt) Close() error  { return nil }
func (s *acceptFakeStmt) NumInput() int { return -1 }

func (s *acceptFakeStmt) Exec(_ []driver.Value) (driver.Result, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	if !strings.Contains(s.query, "UPDATE provider_redemption_tokens") {
		return nil, fmt.Errorf("fake: unexpected Exec query: %s", s.query)
	}
	vals := hookLiterals(s.query)
	if len(vals) < 2 {
		return nil, fmt.Errorf("fake: cannot parse consume from %q", s.query)
	}
	consumed, err := parseFakeTime(vals[0])
	if err != nil {
		return nil, fmt.Errorf("fake: cannot parse consumed_at %q", vals[0])
	}
	tok, ok := s.store.tokens[vals[1]]
	if !ok || tok.consumedAt != nil {
		return acceptFakeResult{n: 0}, nil
	}
	at := consumed
	tok.consumedAt = &at
	return acceptFakeResult{n: 1}, nil
}

type acceptFakeResult struct{ n int64 }

func (r acceptFakeResult) LastInsertId() (int64, error) {
	return 0, errors.New("fake: no last insert id")
}
func (r acceptFakeResult) RowsAffected() (int64, error) { return r.n, nil }

func (s *acceptFakeStmt) Query(_ []driver.Value) (driver.Rows, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	if !strings.Contains(s.query, "FROM provider_redemption_tokens") {
		return nil, fmt.Errorf("fake: unexpected Query query: %s", s.query)
	}
	vals := hookLiterals(s.query)
	if len(vals) < 1 {
		return nil, fmt.Errorf("fake: cannot parse find from %q", s.query)
	}
	tok, ok := s.store.tokens[vals[0]]
	cols := []string{"submission_key", "email_lookup", "token_hash", "expires_at", "consumed_at"}
	if !ok {
		return &acceptFakeRows{cols: cols}, nil
	}
	var consumed driver.Value
	if tok.consumedAt != nil {
		consumed = *tok.consumedAt
	}
	return &acceptFakeRows{
		cols: cols,
		rows: [][]driver.Value{{tok.submissionKey, tok.emailLookup, tok.tokenHash, tok.expiresAt, consumed}},
	}, nil
}

type acceptFakeRows struct {
	cols []string
	rows [][]driver.Value
	pos  int
}

func (r *acceptFakeRows) Columns() []string { return r.cols }
func (r *acceptFakeRows) Close() error      { return nil }
func (r *acceptFakeRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.pos])
	r.pos++
	return nil
}

// newAcceptSvc wires a Service whose OpenTenant opens a fresh bun
// handle over the given fake store; every opener call shares it.
func newAcceptSvc(store *acceptFakeStore) *Service {
	return NewService(Deps{
		OpenTenant: func(string) (*bun.DB, error) {
			sqldb := sql.OpenDB(acceptFakeDriver{store: store})
			return bun.NewDB(sqldb, pgdialect.New()), nil
		},
	})
}

func acceptCtx(tenantID uuid.UUID) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: tenantID.String(),
	})
}

func hashToken(bare string) string {
	sum := sha256.Sum256([]byte(bare))
	return hex.EncodeToString(sum[:])
}

func seedToken(store *acceptFakeStore, bare, emailLookup string, expiresAt time.Time, consumedAt *time.Time) {
	store.tokens[hashToken(bare)] = &acceptFakeToken{
		submissionKey: "key-1",
		emailLookup:   emailLookup,
		tokenHash:     hashToken(bare),
		expiresAt:     expiresAt,
		consumedAt:    consumedAt,
	}
}

// TKT-331i — Token-only accept succeeds: no JWT, only the
// redemption token; the row is consumed atomically (single-use).
// Same-token repeat (user ruling 2026-11-09): the second accept
// with the SAME bare token recalls the already-accepted shape
// instead of refusing — one consumed row, the consumed_at
// untouched by the recall, and no second row created.
func TestAcceptRedemptionTokenOnlySucceeds(t *testing.T) {
	tenantID := uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, "bare-token-good", "tag-1", time.Now().Add(time.Hour), nil)
	svc := newAcceptSvc(store)

	resp, err := svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
		RedemptionToken: "bare-token-good",
		Record:          []byte("opaque-record"),
	})
	if err != nil {
		t.Fatalf("token-only accept: %v", err)
	}
	if !resp.GetAccepted() {
		t.Fatal("accepted = false, want true")
	}
	consumedAt := store.tokens[hashToken("bare-token-good")].consumedAt
	if consumedAt == nil {
		t.Fatal("accept did not consume the token")
	}
	// Same token again: success-shaped recall, not a refusal.
	resp, err = svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
		RedemptionToken: "bare-token-good",
		Record:          []byte("opaque-record"),
	})
	if err != nil {
		t.Fatalf("same-token repeat: %v", err)
	}
	if !resp.GetAccepted() {
		t.Fatal("same-token repeat: accepted = false, want true")
	}
	if got := store.tokens[hashToken("bare-token-good")].consumedAt; got == nil || !got.Equal(*consumedAt) {
		t.Fatal("same-token repeat re-consumed the token")
	}
	if len(store.tokens) != 1 {
		t.Fatalf("same-token repeat created a second token row: %d rows", len(store.tokens))
	}
}

// Same-token idempotent, different-token refused: after a
// successful accept, a repeat of the SAME token succeeds, but a
// different token (unknown, or expired) entering the accept path
// still gets the one generic NotFound shape, and the refusal
// consumes nothing.
func TestAcceptRedemptionSameTokenIdempotentDifferentTokenRefused(t *testing.T) {
	tenantID := uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, "bare-token-a", "tag-1", time.Now().Add(time.Hour), nil)
	seedToken(store, "bare-token-expired", "tag-1", time.Now().Add(-time.Hour), nil)
	svc := newAcceptSvc(store)

	for i := 0; i < 2; i++ {
		resp, err := svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
			RedemptionToken: "bare-token-a",
			Record:          []byte("opaque-record"),
		})
		if err != nil || !resp.GetAccepted() {
			t.Fatalf("accept #%d: resp=%v err=%v, want success", i+1, resp, err)
		}
	}
	for _, bare := range []string{"bare-token-never-minted", "bare-token-expired"} {
		if _, err := svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
			RedemptionToken: bare,
			Record:          []byte("opaque-record"),
		}); status.Code(err) != codes.NotFound || status.Convert(err).Message() != "invite not found" {
			t.Fatalf("different token %q: want generic NotFound 'invite not found', got %v", bare, err)
		}
	}
	if got := store.tokens[hashToken("bare-token-expired")].consumedAt; got != nil {
		t.Fatal("different-token refusal consumed the expired row")
	}
	if len(store.tokens) != 2 {
		t.Fatalf("want exactly the 2 seeded rows, got %d", len(store.tokens))
	}
}

// TKT-331i — Missing, invalid, and expired tokens all refuse
// with the one generic NotFound shape: no oracle. A pre-consumed
// token is no longer a refusal case: it is the same-token
// recall case (see TestAcceptRedemptionTokenOnlySucceeds).
func TestAcceptRedemptionRefusalsGeneric(t *testing.T) {
	tenantID := uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, "bare-token-expired", "tag-1", time.Now().Add(-time.Hour), nil)
	svc := newAcceptSvc(store)

	cases := map[string]*providerv1.AcceptRedemptionRequest{
		"missing": {RedemptionToken: "", Record: []byte("r")},
		"invalid": {RedemptionToken: "bare-token-never-minted", Record: []byte("r")},
		"expired": {RedemptionToken: "bare-token-expired", Record: []byte("r")},
	}
	for name, req := range cases {
		_, err := svc.AcceptRedemption(acceptCtx(tenantID), req)
		if status.Code(err) != codes.NotFound || status.Convert(err).Message() != "invite not found" {
			t.Errorf("%s: want generic NotFound 'invite not found', got %v", name, err)
		}
	}
	// A refusal never consumes a live row.
	if got := store.tokens[hashToken("bare-token-expired")].consumedAt; got != nil {
		t.Fatal("expired refusal consumed the row")
	}
}

// TKT-331i — A record-less accept has not gone through the
// ceremony layering and refuses; the token is not consumed.
func TestAcceptRedemptionRecordlessRefused(t *testing.T) {
	tenantID := uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, "bare-token-good", "tag-1", time.Now().Add(time.Hour), nil)
	svc := newAcceptSvc(store)

	if _, err := svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
		RedemptionToken: "bare-token-good",
	}); status.Code(err) != codes.NotFound {
		t.Fatalf("record-less accept: want NotFound, got %v", err)
	}
	if got := store.tokens[hashToken("bare-token-good")].consumedAt; got != nil {
		t.Fatal("record-less refusal consumed the token")
	}
}

// TKT-331i — No attached tenancy refuses generically; a token
// minted in another tenant's schema is invisible (tenant match
// is structural, through the tenant-scoped handle).
func TestAcceptRedemptionTenancyRequired(t *testing.T) {
	tenantA, tenantB := uuid.New(), uuid.New()
	storeA := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(storeA, "bare-token-a", "tag-1", time.Now().Add(time.Hour), nil)
	svcA := newAcceptSvc(storeA)
	svcB := newAcceptSvc(&acceptFakeStore{tokens: map[string]*acceptFakeToken{}})

	// No tenancy attached.
	if _, err := svcA.AcceptRedemption(context.Background(), &providerv1.AcceptRedemptionRequest{
		RedemptionToken: "bare-token-a", Record: []byte("r"),
	}); status.Code(err) != codes.NotFound {
		t.Fatalf("no-tenancy accept: want NotFound, got %v", err)
	}
	// Tenant B's handle cannot see tenant A's token.
	if _, err := svcB.AcceptRedemption(acceptCtx(tenantB), &providerv1.AcceptRedemptionRequest{
		RedemptionToken: "bare-token-a", Record: []byte("r"),
	}); status.Code(err) != codes.NotFound {
		t.Fatalf("cross-tenant accept: want NotFound, got %v", err)
	}
	if got := storeA.tokens[hashToken("bare-token-a")].consumedAt; got != nil {
		t.Fatal("cross-tenant refusal consumed the token")
	}
	_ = tenantA
}
