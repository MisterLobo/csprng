package journey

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

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// approvalBunStore is a hermetic database/sql driver standing in
// for the tenant schema's provider_evidence_submissions and
// provider_redemption_tokens tables. It understands exactly the
// statements the Bun approval-send adapters issue (pending SELECT,
// rotation UPDATE, token INSERT, token list SELECT) and keeps
// in-memory tables, so mint/hash-at-rest, copy-only fields, and
// rotation are exercised end to end with no infra.
type approvalBunStore struct {
	mu      sync.Mutex
	pending map[string]approvalBunPending
	tokens  []approvalBunToken
}

type approvalBunPending struct {
	key, emailLookup, encryptedEmail, status string
}

type approvalBunToken struct {
	submissionKey, emailLookup, tokenHash string
	expiresAt                             time.Time
	consumedAt                            *time.Time
}

type approvalBunDriver struct{ store *approvalBunStore }

func (d approvalBunDriver) Open(string) (driver.Conn, error) {
	return &approvalBunConn{store: d.store}, nil
}
func (d approvalBunDriver) Connect(context.Context) (driver.Conn, error) {
	return &approvalBunConn{store: d.store}, nil
}
func (d approvalBunDriver) Driver() driver.Driver { return d }

type approvalBunConn struct{ store *approvalBunStore }

func (c *approvalBunConn) Prepare(query string) (driver.Stmt, error) {
	return &approvalBunStmt{store: c.store, query: query}, nil
}
func (c *approvalBunConn) Close() error { return nil }
func (c *approvalBunConn) Begin() (driver.Tx, error) {
	return approvalBunTx{}, nil
}

// BeginTx lets Bun open a transaction for the commit step.
func (c *approvalBunConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return approvalBunTx{}, nil
}

type approvalBunTx struct{}

func (approvalBunTx) Commit() error   { return nil }
func (approvalBunTx) Rollback() error { return nil }

type approvalBunStmt struct {
	store *approvalBunStore
	query string
}

func (s *approvalBunStmt) Close() error  { return nil }
func (s *approvalBunStmt) NumInput() int { return -1 }

// parseFakeTime parses the timestamp literals Bun's pgdialect
// formats into queries.
func parseFakeTime(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05.999999-07:00", "2006-01-02 15:04:05.999999-07"} {
		if tm, err := time.Parse(layout, s); err == nil {
			return tm, nil
		}
	}
	return time.Time{}, fmt.Errorf("fake: cannot parse time %q", s)
}

// approvalQuotedLiterals extracts the single-quoted string
// literals from a bun-formatted query, undoing ” escaping.
func approvalQuotedLiterals(query string) []string {
	var out []string
	rest := query
	for {
		start := strings.Index(rest, "'")
		if start < 0 {
			return out
		}
		rest = rest[start+1:]
		var b strings.Builder
		for {
			end := strings.Index(rest, "'")
			if end < 0 {
				return out
			}
			b.WriteString(rest[:end])
			if strings.HasPrefix(rest[end:], "''") {
				b.WriteString("'")
				rest = rest[end+2:]
				continue
			}
			rest = rest[end+1:]
			break
		}
		out = append(out, b.String())
	}
}

func (s *approvalBunStmt) Exec(_ []driver.Value) (driver.Result, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	vals := approvalQuotedLiterals(s.query)
	switch {
	case strings.Contains(s.query, "UPDATE provider_redemption_tokens"):
		if len(vals) < 2 {
			return nil, fmt.Errorf("fake: cannot parse rotate values from %q", s.query)
		}
		// vals: consumed_at literal (time string), submission_key.
		consumed, err := time.Parse(time.RFC3339Nano, vals[0])
		if err != nil {
			consumed, err = parseFakeTime(vals[0])
			if err != nil {
				return nil, fmt.Errorf("fake: cannot parse consumed_at %q", vals[0])
			}
		}
		for i := range s.store.tokens {
			if s.store.tokens[i].submissionKey == vals[1] && s.store.tokens[i].consumedAt == nil {
				at := consumed
				s.store.tokens[i].consumedAt = &at
			}
		}
		return approvalBunResult{n: 1}, nil
	case strings.Contains(s.query, "INSERT INTO provider_redemption_tokens"):
		if len(vals) < 4 {
			return nil, fmt.Errorf("fake: cannot parse insert values from %q", s.query)
		}
		// VALUES (gen_random_uuid(), submission_key, email_lookup,
		// token_hash, expires_at, NULL, created_at): the quoted
		// literals are exactly those five-plus-one in order.
		expires, err := time.Parse(time.RFC3339Nano, vals[3])
		if err != nil {
			expires, err = parseFakeTime(vals[3])
			if err != nil {
				return nil, fmt.Errorf("fake: cannot parse expires_at %q", vals[3])
			}
		}
		s.store.tokens = append(s.store.tokens, approvalBunToken{
			submissionKey: vals[0], emailLookup: vals[1], tokenHash: vals[2], expiresAt: expires,
		})
		return approvalBunResult{n: 1}, nil
	default:
		return nil, fmt.Errorf("fake: unexpected Exec query: %s", s.query)
	}
}

type approvalBunResult struct{ n int64 }

func (r approvalBunResult) LastInsertId() (int64, error) {
	return 0, errors.New("fake: no last insert id")
}
func (r approvalBunResult) RowsAffected() (int64, error) { return r.n, nil }

func (s *approvalBunStmt) Query(_ []driver.Value) (driver.Rows, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	key := ""
	if idx := strings.Index(s.query, "submission_key = "); idx >= 0 {
		if vals := approvalQuotedLiterals(s.query[idx:]); len(vals) > 0 {
			key = vals[0]
		}
	}
	switch {
	case strings.Contains(s.query, "provider_evidence_submissions"):
		rec, ok := s.store.pending[key]
		if !ok {
			return &approvalBunRows{cols: []string{"submission_key", "email_lookup", "encrypted_email", "status"}}, nil
		}
		return &approvalBunRows{
			cols: []string{"submission_key", "email_lookup", "encrypted_email", "status"},
			rows: [][]driver.Value{{rec.key, rec.emailLookup, []byte(rec.encryptedEmail), rec.status}},
		}, nil
	case strings.Contains(s.query, "provider_redemption_tokens"):
		var rows [][]driver.Value
		for _, tok := range s.store.tokens {
			if tok.submissionKey != key {
				continue
			}
			var consumed driver.Value
			if tok.consumedAt != nil {
				consumed = *tok.consumedAt
			}
			rows = append(rows, []driver.Value{tok.submissionKey, tok.emailLookup, tok.tokenHash, tok.expiresAt, consumed})
		}
		return &approvalBunRows{
			cols: []string{"submission_key", "email_lookup", "token_hash", "expires_at", "consumed_at"},
			rows: rows,
		}, nil
	default:
		return nil, fmt.Errorf("fake: unexpected Query query: %s", s.query)
	}
}

type approvalBunRows struct {
	cols []string
	rows [][]driver.Value
	pos  int
}

func (r *approvalBunRows) Columns() []string { return r.cols }
func (r *approvalBunRows) Close() error      { return nil }
func (r *approvalBunRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.pos])
	r.pos++
	return nil
}

func newApprovalBun(t *testing.T) (*approvalBunStore, *bun.DB) {
	t.Helper()
	store := &approvalBunStore{pending: map[string]approvalBunPending{
		"key-1": {key: "key-1", emailLookup: "tag-1", encryptedEmail: "fake:applicant@example.com", status: "pending_review"},
	}}
	sqldb := sql.OpenDB(approvalBunDriver{store: store})
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return store, db
}

// TestBunApprovalStoresMintHashOnly proves the production Bun
// adapters: the pending record reads back, the commit rotates
// prior rows and inserts exactly one fresh hash-only row copying
// submission_key/email_lookup only (no requirement-set column is
// ever written), and the list seam reads the minted rows back.
func TestBunApprovalStoresMintHashOnly(t *testing.T) {
	store, db := newApprovalBun(t)
	subs := NewBunApprovalSubmissionStore(db)
	toks := NewBunApprovalTokenStore(db)
	ctx := context.Background()

	pending, err := subs.FindPendingSubmission(ctx, "key-1")
	if err != nil {
		t.Fatalf("FindPendingSubmission: %v", err)
	}
	if pending == nil || pending.SubmissionKey != "key-1" || pending.EmailLookup != "tag-1" ||
		string(pending.EncryptedEmail) != "fake:applicant@example.com" || pending.Status != "pending_review" {
		t.Fatalf("pending = %+v, want the seeded pending_review row", pending)
	}
	if missing, err := subs.FindPendingSubmission(ctx, "absent"); err != nil || missing != nil {
		t.Fatalf("FindPendingSubmission(absent) = (%v, %v), want (nil, nil)", missing, err)
	}

	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	token := "test-token-bun-1"
	sum := sha256.Sum256([]byte(token))
	row := ApprovalToken{
		SubmissionKey: "key-1",
		EmailLookup:   "tag-1",
		TokenHash:     hex.EncodeToString(sum[:]),
		ExpiresAt:     now.Add(approvalTokenTTL),
	}
	if err := toks.CommitApprovalToken(ctx, row, now); err != nil {
		t.Fatalf("CommitApprovalToken: %v", err)
	}
	if len(store.tokens) != 1 {
		t.Fatalf("stored token rows = %d, want exactly 1", len(store.tokens))
	}
	stored := store.tokens[0]
	if stored.tokenHash != row.TokenHash || stored.submissionKey != "key-1" || stored.emailLookup != "tag-1" {
		t.Errorf("stored row = %+v, want hash-only row copying submission_key/email_lookup", stored)
	}
	if stored.consumedAt != nil {
		t.Errorf("fresh row consumed_at = %v, want NULL", stored.consumedAt)
	}

	// Rotation: a second commit consumes the prior row and adds
	// exactly one fresh row.
	second := row
	sum2 := sha256.Sum256([]byte("test-token-bun-2"))
	second.TokenHash = hex.EncodeToString(sum2[:])
	if err := toks.CommitApprovalToken(ctx, second, now.Add(time.Hour)); err != nil {
		t.Fatalf("second CommitApprovalToken: %v", err)
	}
	if len(store.tokens) != 2 {
		t.Fatalf("stored token rows = %d, want exactly 2 (one consumed, one fresh)", len(store.tokens))
	}
	if store.tokens[0].consumedAt == nil {
		t.Error("prior row consumed_at = nil, want set by rotation")
	}
	if store.tokens[1].consumedAt != nil {
		t.Error("fresh row consumed_at set, want NULL")
	}

	listed, err := toks.TokensForSubmission(ctx, "key-1")
	if err != nil {
		t.Fatalf("TokensForSubmission: %v", err)
	}
	if len(listed) != 2 || listed[0].TokenHash != row.TokenHash || listed[1].TokenHash != second.TokenHash {
		t.Fatalf("listed = %+v, want the two minted rows in order", listed)
	}
	if listed[0].ConsumedAt == nil || listed[1].ConsumedAt != nil {
		t.Errorf("listed consumed_at = (%v, %v), want (set, NULL)", listed[0].ConsumedAt, listed[1].ConsumedAt)
	}
}
