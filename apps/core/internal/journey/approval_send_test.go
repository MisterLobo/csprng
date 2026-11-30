package journey

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeApprovalSubmissions is the in-memory ApprovalSubmissionStore.
type fakeApprovalSubmissions struct {
	rows map[string]*PendingSubmission
}

func (f *fakeApprovalSubmissions) FindPendingSubmission(_ context.Context, key string) (*PendingSubmission, error) {
	row, ok := f.rows[key]
	if !ok {
		return nil, nil
	}
	cp := *row
	return &cp, nil
}

// fakeApprovalTokens is the in-memory ApprovalTokenStore: commit
// rotates (consumes prior unconsumed rows) and inserts one fresh
// row, mirroring the single-transaction contract.
type fakeApprovalTokens struct {
	rows []ApprovalToken
}

func (f *fakeApprovalTokens) CommitApprovalToken(_ context.Context, token ApprovalToken, now time.Time) error {
	for i := range f.rows {
		if f.rows[i].SubmissionKey == token.SubmissionKey && f.rows[i].ConsumedAt == nil {
			at := now
			f.rows[i].ConsumedAt = &at
		}
	}
	f.rows = append(f.rows, token)
	return nil
}

func (f *fakeApprovalTokens) TokensForSubmission(_ context.Context, key string) ([]ApprovalToken, error) {
	var out []ApprovalToken
	for _, r := range f.rows {
		if r.SubmissionKey == key {
			out = append(out, r)
		}
	}
	return out, nil
}

type recordingMailer struct {
	calls  int
	tos    []string
	bodies []string
	err    error
}

func (m *recordingMailer) Send(_ context.Context, to, _, body string) error {
	m.calls++
	m.tos = append(m.tos, to)
	m.bodies = append(m.bodies, body)
	return m.err
}

func approvalFixture(t *testing.T, mail *recordingMailer) (*Service, *fakeApprovalTokens, *[]string) {
	t.Helper()
	subs := &fakeApprovalSubmissions{rows: map[string]*PendingSubmission{
		"key-1": {
			SubmissionKey:  "key-1",
			EmailLookup:    "tag-1",
			EncryptedEmail: []byte("fake:applicant@example.com"),
			Status:         "pending_review",
		},
	}}
	toks := &fakeApprovalTokens{}
	var logs []string
	svc := &Service{
		Mail:                mail,
		ApprovalSubmissions: subs,
		ApprovalTokens:      toks,
		DecryptEmail: func(_ context.Context, ciphertext string) (string, error) {
			const prefix = "fake:"
			if !strings.HasPrefix(ciphertext, prefix) {
				return "", errors.New("test decrypt: bad ciphertext")
			}
			return strings.TrimPrefix(ciphertext, prefix), nil
		},
		approvalLog: func(e string) { logs = append(logs, e) },
		Cfg: Config{
			Now:      func() time.Time { return time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC) },
			NewToken: func() (string, error) { return "test-token-abc123", nil },
		},
	}
	return svc, toks, &logs
}

// AC1 — Happy path: exactly one token row minted (hash only),
// link composed via InviteAcceptURL, fresh row unconsumed.
func TestSendApprovalLinkMintsOneToken(t *testing.T) {
	mail := &recordingMailer{}
	svc, toks, _ := approvalFixture(t, mail)
	tok, err := svc.SendApprovalLink(context.Background(), "key-1")
	if err != nil {
		t.Fatalf("SendApprovalLink: %v", err)
	}
	if tok != "test-token-abc123" {
		t.Errorf("returned token = %q, want the minted bare token (auto-release carries it in the response)", tok)
	}
	rows, _ := toks.TokensForSubmission(context.Background(), "key-1")
	if len(rows) != 1 {
		t.Fatalf("token rows = %d, want exactly 1", len(rows))
	}
	row := rows[0]
	sum := sha256.Sum256([]byte("test-token-abc123"))
	if row.TokenHash != hex.EncodeToString(sum[:]) {
		t.Errorf("token_hash = %q, want SHA-256 hex of the bare token", row.TokenHash)
	}
	if row.SubmissionKey != "key-1" || row.EmailLookup != "tag-1" {
		t.Errorf("copied fields = (%q, %q), want (key-1, tag-1)", row.SubmissionKey, row.EmailLookup)
	}
	if row.ConsumedAt != nil {
		t.Errorf("fresh row consumed_at = %v, want NULL", row.ConsumedAt)
	}
	if mail.calls != 1 || mail.tos[0] != "applicant@example.com" {
		t.Fatalf("mailer calls = %d tos = %v, want 1 call to the decrypted recipient", mail.calls, mail.tos)
	}
	want := InviteAcceptURL(svc.inviteAppBaseURL(), "test-token-abc123")
	if !strings.Contains(mail.bodies[0], want) {
		t.Errorf("email body lacks the InviteAcceptURL link %q", want)
	}
}

// AC2 — Decrypt failure fails closed: no token row retained, the
// pending record stays pending_review.
func TestSendApprovalLinkDecryptFailureFailsClosed(t *testing.T) {
	mail := &recordingMailer{}
	svc, toks, _ := approvalFixture(t, mail)
	svc.DecryptEmail = func(_ context.Context, _ string) (string, error) {
		return "", errors.New("transit down")
	}
	if tok, err := svc.SendApprovalLink(context.Background(), "key-1"); err == nil || tok != "" {
		t.Fatal("SendApprovalLink: want a decrypt error and no token, got nil/empty-violation")
	}
	rows, _ := toks.TokensForSubmission(context.Background(), "key-1")
	if len(rows) != 0 {
		t.Errorf("token rows retained = %d, want 0 (rollback)", len(rows))
	}
	if mail.calls != 0 {
		t.Errorf("mailer calls = %d, want 0", mail.calls)
	}
	pending, _ := svc.ApprovalSubmissions.FindPendingSubmission(context.Background(), "key-1")
	if pending.Status != "pending_review" {
		t.Errorf("pending status = %q, want pending_review", pending.Status)
	}
}

// AC3 — SMTP failure fails closed: no token row retained, the
// pending record stays pending_review.
func TestSendApprovalLinkSMTPFailureFailsClosed(t *testing.T) {
	mail := &recordingMailer{err: errors.New("smtp down")}
	svc, toks, _ := approvalFixture(t, mail)
	if tok, err := svc.SendApprovalLink(context.Background(), "key-1"); err == nil || tok != "" {
		t.Fatal("SendApprovalLink: want an SMTP error and no token, got nil/empty-violation")
	}
	rows, _ := toks.TokensForSubmission(context.Background(), "key-1")
	if len(rows) != 0 {
		t.Errorf("token rows retained = %d, want 0 (rollback)", len(rows))
	}
	pending, _ := svc.ApprovalSubmissions.FindPendingSubmission(context.Background(), "key-1")
	if pending.Status != "pending_review" {
		t.Errorf("pending status = %q, want pending_review", pending.Status)
	}
}

// AC4 — Rotation: a second send consumes the prior unconsumed row
// and mints exactly one fresh row.
func TestSendApprovalLinkRotation(t *testing.T) {
	mail := &recordingMailer{}
	svc, toks, _ := approvalFixture(t, mail)
	n := 0
	svc.Cfg.NewToken = func() (string, error) {
		n++
		return "token-" + string(rune('0'+n)), nil
	}
	ctx := context.Background()
	if _, err := svc.SendApprovalLink(ctx, "key-1"); err != nil {
		t.Fatalf("first send: %v", err)
	}
	if _, err := svc.SendApprovalLink(ctx, "key-1"); err != nil {
		t.Fatalf("second send: %v", err)
	}
	rows, _ := toks.TokensForSubmission(ctx, "key-1")
	if len(rows) != 2 {
		t.Fatalf("token rows = %d, want exactly 2 (one consumed, one fresh)", len(rows))
	}
	if rows[0].ConsumedAt == nil {
		t.Error("prior row consumed_at = nil, want set by rotation")
	}
	if rows[1].ConsumedAt != nil {
		t.Error("fresh row consumed_at set, want NULL")
	}
	if mail.calls != 2 {
		t.Errorf("mailer calls = %d, want 2 (one email per send)", mail.calls)
	}
}

// AC10 — The emitted send log event carries no token= substring.
func TestSendApprovalLinkLogStripsToken(t *testing.T) {
	mail := &recordingMailer{}
	svc, _, logs := approvalFixture(t, mail)
	if _, err := svc.SendApprovalLink(context.Background(), "key-1"); err != nil {
		t.Fatalf("SendApprovalLink: %v", err)
	}
	if len(*logs) == 0 {
		t.Fatal("no log event emitted, want one token-stripped event")
	}
	for _, e := range *logs {
		if strings.Contains(e, "test-token-abc123") {
			t.Errorf("log event leaks the bare token: %q", e)
		}
	}
	joined := strings.Join(*logs, "\n")
	if strings.Contains(joined, "token=test-token") {
		t.Errorf("log event carries a live token= value: %q", joined)
	}
}
