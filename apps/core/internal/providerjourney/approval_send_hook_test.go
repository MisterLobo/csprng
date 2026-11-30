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

	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// hookStore is a hermetic database/sql driver standing in for the
// tenant schema's provider_evidence_submissions and
// provider_redemption_tokens tables. It understands exactly the
// statements the SubmitEvidence tutoring POST and the production
// approval-send hook issue (pending SELECT/INSERT, token rotation
// UPDATE, token INSERT), so the prod-wiring path runs end to end
// with no infra: pending insert → hook (pending read, decrypt,
// mint, send, commit) → fake auto-release.
type hookStore struct {
	mu      sync.Mutex
	pending map[string]hookPending
	tokens  []hookToken
}

type hookPending struct {
	id, key, setKey, status, emailLookup, encryptedEmail string
}

type hookToken struct {
	submissionKey, emailLookup, tokenHash string
	consumedAt                            *time.Time
}

type hookDriver struct{ store *hookStore }

func (d hookDriver) Open(string) (driver.Conn, error) { return &hookConn{store: d.store}, nil }
func (d hookDriver) Connect(context.Context) (driver.Conn, error) {
	return &hookConn{store: d.store}, nil
}
func (d hookDriver) Driver() driver.Driver { return d }

type hookConn struct{ store *hookStore }

func (c *hookConn) Prepare(query string) (driver.Stmt, error) {
	return &hookStmt{store: c.store, query: query}, nil
}
func (c *hookConn) Close() error              { return nil }
func (c *hookConn) Begin() (driver.Tx, error) { return hookTx{}, nil }
func (c *hookConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return hookTx{}, nil
}

type hookTx struct{}

func (hookTx) Commit() error   { return nil }
func (hookTx) Rollback() error { return nil }

type hookStmt struct {
	store *hookStore
	query string
}

func (s *hookStmt) Close() error  { return nil }
func (s *hookStmt) NumInput() int { return -1 }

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

// hookLiterals extracts the single-quoted string literals from a
// bun-formatted query, undoing ” escaping.
func hookLiterals(query string) []string {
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

func (s *hookStmt) Exec(_ []driver.Value) (driver.Result, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	vals := hookLiterals(s.query)
	switch {
	case strings.Contains(s.query, "INSERT INTO provider_evidence_submissions") ||
		strings.Contains(s.query, "INSERT"):
		if strings.Contains(s.query, "provider_redemption_tokens") {
			if len(vals) < 3 {
				return nil, fmt.Errorf("fake: cannot parse token insert from %q", s.query)
			}
			s.store.tokens = append(s.store.tokens, hookToken{
				submissionKey: vals[0], emailLookup: vals[1], tokenHash: vals[2],
			})
			return hookResult{n: 1}, nil
		}
		if len(vals) < 6 {
			return nil, fmt.Errorf("fake: cannot parse pending insert from %q", s.query)
		}
		// insertPendingSubmission column order: id,
		// submission_key, requirement_set_key, status,
		// email_lookup, encrypted_email.
		s.store.pending[vals[1]] = hookPending{
			id: vals[0], key: vals[1], setKey: vals[2], status: vals[3],
			emailLookup: vals[4], encryptedEmail: vals[5],
		}
		return hookResult{n: 1}, nil
	case strings.Contains(s.query, "UPDATE provider_redemption_tokens"):
		if len(vals) < 2 {
			return nil, fmt.Errorf("fake: cannot parse rotate from %q", s.query)
		}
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
		return hookResult{n: 1}, nil
	default:
		return nil, fmt.Errorf("fake: unexpected Exec query: %s", s.query)
	}
}

type hookResult struct{ n int64 }

func (r hookResult) LastInsertId() (int64, error) {
	return 0, errors.New("fake: no last insert id")
}
func (r hookResult) RowsAffected() (int64, error) { return r.n, nil }

func (s *hookStmt) Query(_ []driver.Value) (driver.Rows, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	key := ""
	if idx := strings.Index(s.query, "submission_key = "); idx >= 0 {
		if vals := hookLiterals(s.query[idx:]); len(vals) > 0 {
			key = vals[0]
		}
	}
	// findReleasedSubmission: token row by submission_key.
	if strings.Contains(s.query, "provider_redemption_tokens") {
		for _, tok := range s.store.tokens {
			if tok.submissionKey == key {
				return &hookRows{cols: []string{"submission_key"}, rows: [][]driver.Value{{key}}}, nil
			}
		}
		return &hookRows{cols: []string{"submission_key"}}, nil
	}
	if !strings.Contains(s.query, "provider_evidence_submissions") {
		return nil, fmt.Errorf("fake: unexpected Query query: %s", s.query)
	}
	rec, ok := s.store.pending[key]
	if !ok {
		return &hookRows{cols: []string{"id", "submission_key", "requirement_set_key", "status", "email_lookup", "encrypted_email"}}, nil
	}
	if strings.Contains(s.query, "email_lookup") {
		// The hook's pending read: submission_key, email_lookup,
		// encrypted_email, status.
		return &hookRows{
			cols: []string{"submission_key", "email_lookup", "encrypted_email", "status"},
			rows: [][]driver.Value{{rec.key, rec.emailLookup, []byte(rec.encryptedEmail), rec.status}},
		}, nil
	}
	// findPendingSubmission: id, submission_key,
	// requirement_set_key, status.
	return &hookRows{
		cols: []string{"id", "submission_key", "requirement_set_key", "status"},
		rows: [][]driver.Value{{rec.id, rec.key, rec.setKey, rec.status}},
	}, nil
}

type hookRows struct {
	cols []string
	rows [][]driver.Value
	pos  int
}

func (r *hookRows) Columns() []string { return r.cols }
func (r *hookRows) Close() error      { return nil }
func (r *hookRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.pos])
	r.pos++
	return nil
}

// hookMailer is the fake EmailSender for the prod-wiring test.
type hookMailer struct{ calls int }

func (m *hookMailer) Send(_ context.Context, _, _, _ string) error {
	m.calls++
	return nil
}

func newHookStore(t *testing.T) (*hookStore, func(string) (*bun.DB, error), *[]string) {
	t.Helper()
	store := &hookStore{pending: map[string]hookPending{}}
	var opened []string
	opener := func(tenantID string) (*bun.DB, error) {
		opened = append(opened, tenantID)
		sqldb := sql.OpenDB(hookDriver{store: store})
		return bun.NewDB(sqldb, pgdialect.New()), nil
	}
	return store, opener, &opened
}

// TestProductionSendApprovalLinkHookTutoringPOST proves the
// prod-wiring path: with Deps.SendApprovalLink built by
// NewProductionSendApprovalLink over the same tenant opener, a
// tutoring (empty-set, auto-release) POST returns a NON-EMPTY
// redemption_token, the token row is stored hash-only copying
// submission_key/email_lookup, and a duplicate keyed POST
// returns the same submission_id with an empty token and no
// second token row (duplicate path unchanged).
func TestProductionSendApprovalLinkHookTutoringPOST(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, opened := newHookStore(t)
	s := evidenceSvcSealIndustry(f, v, opener, &fakeSeal{}, &fakeIndustryReader{industry: "tutoring"})
	rel := newFakeAutoRelease(&fakePendingDriver{rows: map[string]pendingRecord{}})
	s.deps.AutoRelease = rel
	mailer := &hookMailer{}
	s.deps.SendApprovalLink = NewProductionSendApprovalLink(opener,
		func(_ context.Context, ciphertext string) (string, error) {
			if ciphertext == "" {
				return "", errors.New("fake: empty ciphertext")
			}
			return "applicant@example.com", nil
		}, mailer)

	ctx := anonymousCtx(anonTenantA, "x-idempotency-key", "key-hook-1")
	resp, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	if err != nil {
		t.Fatalf("SubmitEvidence tutoring: %v", err)
	}
	token := resp.GetRedemptionToken()
	if token == "" {
		t.Fatal("redemption_token is empty, want the minted token on the prod-wiring path")
	}
	if resp.GetSubmissionId() == "" {
		t.Fatal("submission_id is empty, want the consumed record id")
	}
	if len(store.tokens) != 1 {
		t.Fatalf("stored token rows = %d, want exactly 1", len(store.tokens))
	}
	sum := sha256.Sum256([]byte(token))
	wantHash := hex.EncodeToString(sum[:])
	stored := store.tokens[0]
	if stored.tokenHash != wantHash {
		t.Errorf("stored token_hash = %q, want SHA-256 hex of the response token %q", stored.tokenHash, wantHash)
	}
	if stored.submissionKey != "key-hook-1" || stored.emailLookup != "hmac-tag" {
		t.Errorf("stored copies = (%q, %q), want (key-hook-1, hmac-tag)", stored.submissionKey, stored.emailLookup)
	}
	if stored.consumedAt != nil {
		t.Errorf("fresh token row consumed_at = %v, want NULL", stored.consumedAt)
	}
	if mailer.calls != 1 {
		t.Errorf("mailer calls = %d, want exactly 1", mailer.calls)
	}
	if len(rel.calls) != 1 {
		t.Errorf("auto-release calls = %d, want exactly 1", len(rel.calls))
	}
	for _, tenant := range *opened {
		if tenant != anonTenantA {
			t.Errorf("OpenTenant tenant = %q, want %q (the call's tenancy)", tenant, anonTenantA)
		}
	}
	if len(*opened) == 0 {
		t.Fatal("OpenTenant never called, want the pending write + hook opens")
	}

	// Duplicate keyed POST: same submission_id, empty token, no
	// second send, no second token row — duplicate path unchanged.
	dup, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	if err != nil {
		t.Fatalf("duplicate SubmitEvidence: %v", err)
	}
	if dup.GetSubmissionId() != resp.GetSubmissionId() {
		t.Errorf("duplicate submission_id = %q, want %q", dup.GetSubmissionId(), resp.GetSubmissionId())
	}
	if tok := dup.GetRedemptionToken(); tok != "" {
		t.Errorf("duplicate redemption_token = %q, want empty (duplicate path unchanged)", tok)
	}
	if len(store.tokens) != 1 {
		t.Errorf("stored token rows after duplicate = %d, want exactly 1", len(store.tokens))
	}
	if mailer.calls != 1 {
		t.Errorf("mailer calls after duplicate = %d, want exactly 1", mailer.calls)
	}
	if len(rel.calls) != 1 {
		t.Errorf("auto-release calls after duplicate = %d, want exactly 1", len(rel.calls))
	}
}

// TestProductionSendApprovalLinkHookWithoutTenantFailsClosed
// proves the hook never sends without a tenant context: no
// opener call, an error (SubmitEvidence maps it to UNAVAILABLE).
func TestProductionSendApprovalLinkHookWithoutTenantFailsClosed(t *testing.T) {
	store, opener, opened := newHookStore(t)
	hook := NewProductionSendApprovalLink(opener, nil, &hookMailer{})
	if tok, err := hook(context.Background(), "key-1"); err == nil || tok != "" {
		t.Fatalf("hook without tenant = (%q, %v), want (\"\", error)", tok, err)
	}
	if len(*opened) != 0 {
		t.Errorf("OpenTenant calls = %d, want 0 without a tenant context", len(*opened))
	}
	if len(store.tokens) != 0 {
		t.Errorf("stored token rows = %d, want 0", len(store.tokens))
	}
}
