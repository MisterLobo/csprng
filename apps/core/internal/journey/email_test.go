// TKT-099 delivery-path tests: send-once on create, skip on replay,
// noop output contents, env gate, and accept-URL shaping.
package journey

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// recordingFake is the interface fake: records every Send call.
type recordingFake struct {
	calls   int
	to      []string
	subject []string
	body    []string
	err     error
}

func (f *recordingFake) Send(_ context.Context, to, subject, body string) error {
	f.calls++
	f.to = append(f.to, to)
	f.subject = append(f.subject, subject)
	f.body = append(f.body, body)
	return f.err
}

func TestCreateInvitationSendsOnce(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	fake := &recordingFake{}
	f.svc.Mail = fake
	f.svc.Cfg.InviteAppBaseURL = "https://app.test"
	id := createWizard(t, f, "acme")

	out, status, err := f.svc.CreateInvitation(ctx, boundSess(id), "acme",
		CreateInvitationRequest{Email: "new@hire.test", Role: "c.provider"}, "k-send-once")
	if err != nil || status != 201 {
		t.Fatalf("create = %v/%d", err, status)
	}
	if fake.calls != 1 {
		t.Fatalf("send calls = %d, want 1", fake.calls)
	}
	if fake.to[0] != "new@hire.test" {
		t.Fatalf("to = %q, want new@hire.test", fake.to[0])
	}
	if !strings.Contains(fake.subject[0], "acme") {
		t.Fatalf("subject = %q, want tenant slug", fake.subject[0])
	}
	// Body carries the accept URL with the minted token (the
	// fixture token is deterministic).
	wantURL := "https://app.test" + DefaultInviteAcceptPath + "?token=test-token-abc123"
	if !strings.Contains(fake.body[0], wantURL) {
		t.Fatalf("body missing accept URL %q:\n%s", wantURL, fake.body[0])
	}
	// …while the API response stays token-free (contract holds).
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "test-token-abc123") {
		t.Fatalf("response leaks token: %s", raw)
	}
}

func TestCreateInvitationReplaySkipsSend(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	fake := &recordingFake{}
	f.svc.Mail = fake
	id := createWizard(t, f, "acme")
	sess := boundSess(id)

	if _, s, err := f.svc.CreateInvitation(ctx, sess, "acme",
		CreateInvitationRequest{Email: "first@play.test", Role: "c.provider"}, "k-no-resend"); err != nil || s != 201 {
		t.Fatalf("first = %v/%d", err, s)
	}
	if fake.calls != 1 {
		t.Fatalf("send calls after create = %d, want 1", fake.calls)
	}
	// Replay with the same key but a DIFFERENT request body: the
	// frozen idempotency path returns the original 200 — and must
	// NOT re-send (a second email would deliver a stale/superseded
	// link and confuse the recipient; the original send stands).
	second, s, err := f.svc.CreateInvitation(ctx, sess, "acme",
		CreateInvitationRequest{Email: "different@play.test", Role: "b2.org_admin"}, "k-no-resend")
	if err != nil || s != 200 {
		t.Fatalf("replay = %v/%d", err, s)
	}
	if second.Invitation.Email != "first@play.test" {
		t.Fatalf("replay email = %q, want original first@play.test", second.Invitation.Email)
	}
	if fake.calls != 1 {
		t.Fatalf("send calls after replay = %d, want 1 (no re-send)", fake.calls)
	}
}

func TestCreateInvitationSendFailureKeeps201(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	fake := &recordingFake{err: errFakeSend}
	f.svc.Mail = fake
	id := createWizard(t, f, "acme")

	// Best-effort delivery: the invite row is the source of truth,
	// so a sender failure must not fail issuance (a 5xx here would
	// push the client to retry into a duplicate row, since no
	// idempotency outcome is stored yet).
	if _, s, err := f.svc.CreateInvitation(ctx, boundSess(id), "acme",
		CreateInvitationRequest{Email: "flaky@hire.test", Role: "c.provider"}, "k-flaky"); err != nil || s != 201 {
		t.Fatalf("create with failing sender = %v/%d, want 201", err, s)
	}
	if fake.calls != 1 {
		t.Fatalf("send calls = %d, want 1", fake.calls)
	}
}

type fakeSendErr string

func (e fakeSendErr) Error() string { return string(e) }

const errFakeSend = fakeSendErr("writer exploded")

func TestNoopPrintsToSubjectURL(t *testing.T) {
	var buf bytes.Buffer
	m := &NoopEmailSender{Out: &buf}
	url := "https://app.test" + DefaultInviteAcceptPath + "?token=tok123"
	if err := m.Send(context.Background(), "dev@local.test", "Invitation to join acme",
		"Accept your invitation:\n"+url+"\n"); err != nil {
		t.Fatalf("noop Send = %v", err)
	}
	out := buf.String()
	for _, want := range []string{"dev@local.test", "Invitation to join acme", url} {
		if !strings.Contains(out, want) {
			t.Fatalf("noop output missing %q:\n%s", want, out)
		}
	}
}

func TestInviteAcceptURL(t *testing.T) {
	if got := InviteAcceptURL("", "abc"); got != DefaultInviteAppBaseURL+DefaultInviteAcceptPath+"?token=abc" {
		t.Fatalf("empty base = %q", got)
	}
	if got := InviteAcceptURL("https://app.test/", "a b+c"); got != "https://app.test"+DefaultInviteAcceptPath+"?token=a+b%2Bc" {
		t.Fatalf("trailing slash / escaping = %q", got)
	}
}

func TestNewNoopEmailSenderFromEnv(t *testing.T) {
	t.Run("explicit disable is silent", func(t *testing.T) {
		t.Setenv("CSPRNG_EMAIL_NOOP", "0")
		if _, ok := NewNoopEmailSenderFromEnv().(SilentEmailSender); !ok {
			t.Fatalf("got %T, want SilentEmailSender", NewNoopEmailSenderFromEnv())
		}
	})
	t.Run("prod profile is silent without force", func(t *testing.T) {
		t.Setenv("CSPRNG_ENV", "production")
		if _, ok := NewNoopEmailSenderFromEnv().(SilentEmailSender); !ok {
			t.Fatalf("got %T, want SilentEmailSender", NewNoopEmailSenderFromEnv())
		}
	})
	t.Run("prod force restores noop", func(t *testing.T) {
		t.Setenv("CSPRNG_ENV", "production")
		t.Setenv("CSPRNG_EMAIL_NOOP_FORCE", "1")
		if _, ok := NewNoopEmailSenderFromEnv().(*NoopEmailSender); !ok {
			t.Fatalf("got %T, want *NoopEmailSender", NewNoopEmailSenderFromEnv())
		}
	})
	t.Run("dev default prints", func(t *testing.T) {
		t.Setenv("CSPRNG_ENV", "development")
		t.Setenv("CSPRNG_EMAIL_NOOP", "")
		t.Setenv("CSPRNG_EMAIL_NOOP_FORCE", "")
		if _, ok := NewNoopEmailSenderFromEnv().(*NoopEmailSender); !ok {
			t.Fatalf("got %T, want *NoopEmailSender", NewNoopEmailSenderFromEnv())
		}
	})
	t.Run("nil mailer defaults without panic", func(t *testing.T) {
		var s *Service
		if s.mailer() == nil {
			t.Fatal("nil-service mailer = nil")
		}
	})
}
