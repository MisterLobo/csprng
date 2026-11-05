package main

// Hermetic tests for admin b1 resend-invite: an in-memory fake
// implements the b1DB seam (dispatching on resendQPendingInvite), a
// stub sealer reuses the b1_test.go idiom, and fake decryptor/mailer
// seams capture the send — no live Postgres or OpenBao required.

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/journey"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var resendTestNow = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

type fakePendingInvite struct {
	id             string
	slug           string
	role           string
	token          string
	expiresAt      time.Time
	encryptedEmail []byte
}

type fakeResendDB struct {
	invites map[string]*fakePendingInvite // key: slug + "|" + tag + "|" + role
}

func resendKey(slug, tag, role string) string { return slug + "|" + tag + "|" + role }

func newFakeResendDB() *fakeResendDB {
	return &fakeResendDB{invites: map[string]*fakePendingInvite{}}
}

func (f *fakeResendDB) seed(slug, email, role, token string, expiresAt time.Time, encryptedEmail []byte) {
	f.invites[resendKey(slug, stubB1Tag(email), role)] = &fakePendingInvite{
		id:             "22222222-2222-4222-8222-222222222222",
		slug:           slug,
		role:           role,
		token:          token,
		expiresAt:      expiresAt,
		encryptedEmail: encryptedEmail,
	}
}

func (f *fakeResendDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if sql != resendQPendingInvite {
		return fakeRow{scan: func(dest ...any) error { return fmt.Errorf("fakeResendDB: unexpected query %q", sql) }}
	}
	slug, tag, role := args[0].(string), args[1].(string), args[2].(string)
	inv, ok := f.invites[resendKey(slug, tag, role)]
	if !ok {
		return noRows()
	}
	return fakeRow{scan: func(dest ...any) error {
		*(dest[0].(*string)) = inv.id
		*(dest[1].(*string)) = inv.slug
		*(dest[2].(*string)) = inv.role
		*(dest[3].(*string)) = inv.token
		*(dest[4].(*time.Time)) = inv.expiresAt
		*(dest[5].(*[]byte)) = inv.encryptedEmail
		return nil
	}}
}

func (f *fakeResendDB) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, fmt.Errorf("fakeResendDB: unexpected exec %q", sql)
}

type fakeDecryptor struct {
	pts map[string]string
	err error
}

func (d fakeDecryptor) DecryptEmail(_ context.Context, ciphertext string) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	pt, ok := d.pts[ciphertext]
	if !ok {
		return "", fmt.Errorf("fakeDecryptor: unknown ciphertext")
	}
	return pt, nil
}

type fakeMailer struct {
	calls []struct{ to, subject, body string }
	err   error
}

func (m *fakeMailer) Send(_ context.Context, to, subject, body string) error {
	if m.err != nil {
		return m.err
	}
	m.calls = append(m.calls, struct{ to, subject, body string }{to, subject, body})
	return nil
}

func resendOpts(slug, email string) resendInviteOptions {
	return resendInviteOptions{TenantSlug: slug, Email: email, AppBaseURL: "https://app.test"}
}

func happyDB() *fakeResendDB {
	db := newFakeResendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "tok-secret-123", resendTestNow.Add(24*time.Hour), []byte("ct:admin@acme.example"))
	return db
}

func happyDecryptor() fakeDecryptor {
	return fakeDecryptor{pts: map[string]string{"ct:admin@acme.example": "admin@acme.example"}}
}

func TestResendInviteHappyPath(t *testing.T) {
	db := happyDB()
	mail := &fakeMailer{}
	res, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "ADMIN@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	if err != nil {
		t.Fatalf("resend: %v", err)
	}
	if res.TenantSlug != "acme" || res.Role != "b2.org_admin" {
		t.Errorf("result = %+v, want slug acme role b2.org_admin", res)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	call := mail.calls[0]
	if call.to != "admin@acme.example" {
		t.Errorf("recipient = %q, want decrypted admin@acme.example", call.to)
	}
	if call.subject != "Invitation to join acme" {
		t.Errorf("subject = %q", call.subject)
	}
	wantURL := journey.InviteAcceptURL("https://app.test", "tok-secret-123")
	if !strings.Contains(call.body, wantURL) {
		t.Errorf("body does not contain accept URL %q:\n%s", wantURL, call.body)
	}
	// The result struct must not carry the token or the recipient:
	// the handler prints only %+v fields, so this is structural.
	if strings.Contains(fmt.Sprintf("%+v", res), "tok-secret-123") {
		t.Errorf("result leaks token: %+v", res)
	}
	if strings.Contains(fmt.Sprintf("%+v", res), "admin@acme.example") {
		t.Errorf("result leaks recipient: %+v", res)
	}
}

func TestResendInviteMissingRow(t *testing.T) {
	db := newFakeResendDB() // nothing seeded: missing or already accepted
	mail := &fakeMailer{}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	mustContain(t, err, "no pending")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0 on refusal", len(mail.calls))
	}
}

func TestResendInviteWrongRoleUnreachable(t *testing.T) {
	db := newFakeResendDB()
	db.seed("acme", "admin@acme.example", "b2.org_member", "tok", resendTestNow.Add(24*time.Hour), []byte("ct:admin@acme.example"))
	mail := &fakeMailer{}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	mustContain(t, err, "no pending")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestResendInviteExpired(t *testing.T) {
	db := newFakeResendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "tok", resendTestNow.Add(-time.Hour), []byte("ct:admin@acme.example"))
	mail := &fakeMailer{}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	mustContain(t, err, "expired")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0 on expired refusal", len(mail.calls))
	}
}

func TestResendInviteEmptyCiphertext(t *testing.T) {
	db := newFakeResendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "tok", resendTestNow.Add(24*time.Hour), nil)
	mail := &fakeMailer{}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	mustContain(t, err, "encrypted_email missing")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestResendInviteDecryptError(t *testing.T) {
	db := happyDB()
	mail := &fakeMailer{}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, fakeDecryptor{err: fmt.Errorf("transit down")}, mail, resendTestNow)
	mustContain(t, err, "decrypt recipient")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestResendInviteSendError(t *testing.T) {
	db := happyDB()
	mail := &fakeMailer{err: fmt.Errorf("smtp down")}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	mustContain(t, err, "send invite email")
}

func TestResendInviteNilSeams(t *testing.T) {
	db := happyDB()
	mail := &fakeMailer{}
	cases := []struct {
		name string
		call func() error
	}{
		{"nil db", func() error {
			_, err := resendPendingInvite(context.Background(), nil, resendOpts("acme", "admin@acme.example"), stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
			return err
		}},
		{"nil blind", func() error {
			_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"), nil, happyDecryptor(), mail, resendTestNow)
			return err
		}},
		{"nil decryptor", func() error {
			_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"), stubB1Sealer{}, nil, mail, resendTestNow)
			return err
		}},
		{"nil mailer", func() error {
			_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"), stubB1Sealer{}, happyDecryptor(), nil, resendTestNow)
			return err
		}},
		{"sealer error", func() error {
			_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"), stubB1Sealer{tagErr: fmt.Errorf("bao down")}, happyDecryptor(), mail, resendTestNow)
			return err
		}},
		{"empty tag", func() error {
			_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"), emptyTagSealer{}, happyDecryptor(), mail, resendTestNow)
			return err
		}},
	}
	for _, tc := range cases {
		if err := tc.call(); err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0 across nil-seam refusals", len(mail.calls))
	}
}

type emptyTagSealer struct{}

func (emptyTagSealer) BlindIndexEmailLookup(context.Context, string) (string, error) { return "", nil }
func (emptyTagSealer) EncryptEmail(context.Context, string) (string, error)          { return "ct", nil }

func TestResendInviteInvalidOptions(t *testing.T) {
	db := happyDB()
	mail := &fakeMailer{}
	for _, opts := range []resendInviteOptions{
		{TenantSlug: "", Email: "admin@acme.example"},
		{TenantSlug: "acme", Email: ""},
		{TenantSlug: "acme", Email: "not-an-email"},
	} {
		if _, err := resendPendingInvite(context.Background(), db, opts, stubB1Sealer{}, happyDecryptor(), mail, resendTestNow); err == nil {
			t.Errorf("opts %+v: expected validation error, got nil", opts)
		}
	}
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestResendInviteEmptyToken(t *testing.T) {
	db := newFakeResendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "", resendTestNow.Add(24*time.Hour), []byte("ct:admin@acme.example"))
	mail := &fakeMailer{}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	mustContain(t, err, "carries no token")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestResendInviteRoleMismatchDefense(t *testing.T) {
	// Even if a row somehow carries another role past the SQL
	// predicate, the Go-side check refuses it.
	db := newFakeResendDB()
	db.invites[resendKey("acme", stubB1Tag("admin@acme.example"), "b2.org_admin")] = &fakePendingInvite{
		id: "x", slug: "acme", role: "c.provider", token: "tok",
		expiresAt: resendTestNow.Add(24 * time.Hour), encryptedEmail: []byte("ct:admin@acme.example"),
	}
	mail := &fakeMailer{}
	_, err := resendPendingInvite(context.Background(), db, resendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyDecryptor(), mail, resendTestNow)
	mustContain(t, err, "is not b2.org_admin")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

var _ authz.BlindIndexer = stubB1Sealer{}

func TestResendInviteCmdWiring(t *testing.T) {
	db := happyDB()
	mail := &fakeMailer{}

	origBlind, origDB, origMail, origDec := resendNewBlind, resendConnectDB, resendNewMailer, resendNewDecryptor
	t.Cleanup(func() {
		resendNewBlind, resendConnectDB, resendNewMailer, resendNewDecryptor = origBlind, origDB, origMail, origDec
	})
	resendNewBlind = func() (authz.BlindIndexer, error) { return stubB1Sealer{}, nil }
	resendConnectDB = func(context.Context) (b1DB, func(), error) { return db, func() {}, nil }
	resendNewMailer = func() journey.EmailSender { return mail }
	resendNewDecryptor = func() emailDecryptor { return happyDecryptor() }

	cmd := newResendInviteCmd()
	var outBuf, errBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--tenant-slug", "acme", "--email", "admin@acme.example", "--app-base-url", "https://app.test"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (stderr: %s)", err, errBuf.String())
	}
	out := outBuf.String()
	if !strings.Contains(out, "invite resent: tenant_slug=acme role=b2.org_admin expires_at=") {
		t.Errorf("stdout = %q, want the resent line", out)
	}
	if strings.Contains(out, "tok-secret-123") || strings.Contains(errBuf.String(), "tok-secret-123") {
		t.Errorf("token leaked to output: stdout=%q stderr=%q", out, errBuf.String())
	}
	if strings.Contains(out, "admin@acme.example") {
		t.Errorf("recipient email leaked to stdout: %q", out)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want 1", len(mail.calls))
	}
}
