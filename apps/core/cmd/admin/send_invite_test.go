package main

// Hermetic tests for admin b1 send-invite: an in-memory fake
// implements the b1DB seam (dispatching on the sendQ* constants), a
// stub sealer reuses the b1_test.go idiom, and fake cipher/mailer
// seams capture the send — no live Postgres or OpenBao required.

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/journey"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var sendTestNow = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

type fakePendingInvite struct {
	id             string
	slug           string
	email          string // plaintext email column ($2) as written by the insert
	role           string
	token          string
	expiresAt      time.Time
	encryptedEmail []byte
}

type fakeSendDB struct {
	invites map[string]*fakePendingInvite // key: slug + "|" + tag + "|" + role
	tenants map[string]*fakeTenant        // key: slug
	// conflictOnce makes the next insert behave as if a racing
	// writer won the email_lookup UNIQUE slot (ON CONFLICT DO
	// NOTHING → no row returned).
	conflictOnce bool
}

// fakeTenant is the public.tenants origin slice the fake serves
// on sendQTenantsOrigin (explicit columns subdomain, website).
type fakeTenant struct {
	subdomain string
	website   *string
}

func strPtr(s string) *string { return &s }

func (f *fakeSendDB) seedTenant(slug, subdomain string, website *string) {
	if f.tenants == nil {
		f.tenants = map[string]*fakeTenant{}
	}
	f.tenants[slug] = &fakeTenant{subdomain: subdomain, website: website}
}

func sendKey(slug, tag, role string) string { return slug + "|" + tag + "|" + role }

func newFakeSendDB() *fakeSendDB {
	return &fakeSendDB{invites: map[string]*fakePendingInvite{}}
}

func (f *fakeSendDB) seed(slug, email, role, token string, expiresAt time.Time, encryptedEmail []byte) {
	f.invites[sendKey(slug, stubB1Tag(email), role)] = &fakePendingInvite{
		id:             "22222222-2222-4222-8222-222222222222",
		slug:           slug,
		role:           role,
		token:          token,
		expiresAt:      expiresAt,
		encryptedEmail: encryptedEmail,
	}
}

func (f *fakeSendDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	switch sql {
	case sendQTenantsOrigin:
		slug := args[0].(string)
		ten, ok := f.tenants[slug]
		if !ok {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = ten.subdomain
			*(dest[1].(**string)) = ten.website
			return nil
		}}
	case sendQPendingInvite:
		slug, tag, role := args[0].(string), args[1].(string), args[2].(string)
		inv, ok := f.invites[sendKey(slug, tag, role)]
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
	case sendQInsertPendingInvite:
		if f.conflictOnce {
			// ON CONFLICT DO NOTHING: a racing writer's live row
			// won the email_lookup UNIQUE slot and is now visible.
			f.conflictOnce = false
			f.invites[sendKey(args[0].(string), args[2].(string), sendInviteRole)] = &fakePendingInvite{
				id:             "44444444-4444-4444-8444-444444444444",
				slug:           args[0].(string),
				role:           sendInviteRole,
				token:          "tok-winner",
				expiresAt:      sendTestNow.Add(24 * time.Hour),
				encryptedEmail: []byte("ct:admin@acme.example"),
			}
			return noRows()
		}
		slug, email, tag := args[0].(string), args[1].(string), args[2].(string)
		if email != "" {
			return fakeRow{scan: func(dest ...any) error {
				return fmt.Errorf("fakeSendDB: plaintext email column must be empty, got %q", email)
			}}
		}
		ct, token := args[3].([]byte), args[5].(string)
		role := args[4].(string)
		expiresAt := args[6].(time.Time)
		inv := &fakePendingInvite{
			id:             "33333333-3333-4333-8333-333333333333",
			slug:           slug,
			email:          email,
			role:           role,
			token:          token,
			expiresAt:      expiresAt,
			encryptedEmail: append([]byte(nil), ct...),
		}
		f.invites[sendKey(slug, tag, role)] = inv
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = inv.id
			*(dest[1].(*string)) = inv.token
			*(dest[2].(*time.Time)) = inv.expiresAt
			*(dest[3].(*[]byte)) = inv.encryptedEmail
			return nil
		}}
	}
	return fakeRow{scan: func(dest ...any) error { return fmt.Errorf("fakeSendDB: unexpected query %q", sql) }}
}

func (f *fakeSendDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if sql != sendQDeletePendingInvite {
		return pgconn.CommandTag{}, fmt.Errorf("fakeSendDB: unexpected exec %q", sql)
	}
	id := args[0].(string)
	for k, inv := range f.invites {
		if inv.id == id {
			delete(f.invites, k)
		}
	}
	return pgconn.CommandTag{}, nil
}

// fakeEmailCipher is the hermetic Transit stand-in: ciphertext is
// "ct:<folded email>" exactly as stubB1Sealer.EncryptEmail produces,
// so seeded rows and freshly created rows decrypt identically.
type fakeEmailCipher struct {
	pts map[string]string
	err error
}

func (d fakeEmailCipher) EncryptEmail(_ context.Context, email string) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	return stubB1Ct(email), nil
}

func (d fakeEmailCipher) DecryptEmail(_ context.Context, ciphertext string) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	pt, ok := d.pts[ciphertext]
	if !ok {
		return "", fmt.Errorf("fakeEmailCipher: unknown ciphertext")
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

func sendOpts(slug, email string) sendInviteOptions {
	return sendInviteOptions{TenantSlug: slug, Email: email, AppBaseURL: "https://app.test"}
}

// expectedSendAcceptURL is the test oracle for the admin accept
// link: <base>/accept/invite?token=<url-escaped token>. It is
// independent of journey.InviteAcceptURL (the TKT-050 provider
// path /providers/invite/accept) on purpose. It deliberately has
// no localhost fallback: the base is always the resolved
// tenant-derived or explicit origin.
func expectedSendAcceptURL(baseURL, token string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return base + "/accept/invite?token=" + url.QueryEscape(token)
}

// usePlatformDomain overrides the platform-domain seam for one
// test (the host of CSPRNG_APP_BASE_URL in production).
func usePlatformDomain(t *testing.T, domain string) {
	t.Helper()
	orig := sendPlatformDomain
	t.Cleanup(func() { sendPlatformDomain = orig })
	sendPlatformDomain = func() string { return domain }
}

// noOverrideOpts avoids the explicit --app-base-url override so
// the tenant record must supply the origin.
func noOverrideOpts(slug, email string) sendInviteOptions {
	return sendInviteOptions{TenantSlug: slug, Email: email}
}

func liveDB() *fakeSendDB {
	db := newFakeSendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "tok-secret-123", sendTestNow.Add(24*time.Hour), []byte("ct:admin@acme.example"))
	return db
}

func happyCipher() fakeEmailCipher {
	return fakeEmailCipher{pts: map[string]string{"ct:admin@acme.example": "admin@acme.example"}}
}

// Reuse: a live pending invite is returned as-is — same token, no
// insert, no delete, exactly one send.
func TestSendInviteReusesLiveInvite(t *testing.T) {
	db := liveDB()
	mail := &fakeMailer{}
	res, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "ADMIN@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Status != sendStatusReused {
		t.Errorf("status = %q, want %q", res.Status, sendStatusReused)
	}
	if res.TenantSlug != "acme" || res.Role != "b2.org_admin" || !res.ExpiresAt.Equal(sendTestNow.Add(24*time.Hour)) {
		t.Errorf("result = %+v, want the stored row's slug/role/expiry", res)
	}
	if len(db.invites) != 1 {
		t.Fatalf("rows = %d, want exactly 1 (no duplicate created)", len(db.invites))
	}
	stored := db.invites[sendKey("acme", stubB1Tag("admin@acme.example"), "b2.org_admin")]
	if stored.token != "tok-secret-123" {
		t.Errorf("stored token = %q, want the original tok-secret-123 (no rotation)", stored.token)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	call := mail.calls[0]
	if call.to != "admin@acme.example" {
		t.Errorf("recipient = %q, want decrypted admin@acme.example", call.to)
	}
	wantURL := expectedSendAcceptURL("https://app.test", "tok-secret-123")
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

// Fresh create: no pending row at all → a new invite is created with
// a fresh token and the sendInviteTTL expiry, then delivered.
func TestSendInviteCreatesFreshInvite(t *testing.T) {
	db := newFakeSendDB()
	mail := &fakeMailer{}
	res, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Status != sendStatusCreated {
		t.Errorf("status = %q, want %q", res.Status, sendStatusCreated)
	}
	if !res.ExpiresAt.Equal(sendTestNow.Add(sendInviteTTL)) {
		t.Errorf("expires_at = %s, want now+sendInviteTTL (%s)", res.ExpiresAt, sendTestNow.Add(sendInviteTTL))
	}
	if len(db.invites) != 1 {
		t.Fatalf("rows = %d, want exactly 1 created", len(db.invites))
	}
	stored := db.invites[sendKey("acme", stubB1Tag("admin@acme.example"), "b2.org_admin")]
	if stored.role != "b2.org_admin" || stored.token == "" {
		t.Errorf("stored row = %+v, want a b2.org_admin row with a minted token", stored)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	wantURL := expectedSendAcceptURL("https://app.test", stored.token)
	if !strings.Contains(mail.calls[0].body, wantURL) {
		t.Errorf("body does not contain the fresh token's accept URL %q:\n%s", wantURL, mail.calls[0].body)
	}
	if mail.calls[0].to != "admin@acme.example" {
		t.Errorf("recipient = %q, want admin@acme.example", mail.calls[0].to)
	}
}

// Insert skips the plaintext email column: the fresh row carries
// the empty string for email (never the folded plaintext), while
// email_lookup and encrypted_email are still written.
func TestSendInviteInsertSkipsPlaintextEmail(t *testing.T) {
	db := newFakeSendDB()
	mail := &fakeMailer{}
	// Pass a mixed-case input so the folded plaintext is distinct
	// from the caller-supplied value.
	if _, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "ADMIN@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow); err != nil {
		t.Fatalf("send: %v", err)
	}
	stored := db.invites[sendKey("acme", stubB1Tag("admin@acme.example"), "b2.org_admin")]
	if stored == nil {
		t.Fatalf("no stored row")
	}
	if stored.email != "" {
		t.Errorf("stored plaintext email = %q, want empty string (plaintext never stored)", stored.email)
	}
	if stored.email == "admin@acme.example" || stored.email == "ADMIN@acme.example" {
		t.Errorf("folded plaintext was passed as a plaintext write: %q", stored.email)
	}
	if string(stored.encryptedEmail) != "ct:admin@acme.example" {
		t.Errorf("stored encrypted_email = %q, want ct:admin@acme.example (recipient still sealed)", stored.encryptedEmail)
	}
}

// Already-accepted: accepted rows are destroyed at accept, so a
// missing row IS the already-accepted state — it creates a fresh
// invite (the same code path as never-issued).
func TestSendInviteAlreadyAcceptedCreatesFresh(t *testing.T) {
	db := liveDB()
	delete(db.invites, sendKey("acme", stubB1Tag("admin@acme.example"), "b2.org_admin")) // accept destroyed it
	mail := &fakeMailer{}
	res, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Status != sendStatusCreated {
		t.Errorf("status = %q, want %q (accepted row destroyed → fresh create)", res.Status, sendStatusCreated)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
}

// Regenerate after expiry: the expired row is deleted and replaced —
// exactly one row survives, with a new token and a new expiry.
func TestSendInviteRegeneratesExpiredInvite(t *testing.T) {
	db := newFakeSendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "tok-stale", sendTestNow.Add(-time.Hour), []byte("ct:admin@acme.example"))
	mail := &fakeMailer{}
	res, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Status != sendStatusRegenerated {
		t.Errorf("status = %q, want %q", res.Status, sendStatusRegenerated)
	}
	if !res.ExpiresAt.Equal(sendTestNow.Add(sendInviteTTL)) {
		t.Errorf("expires_at = %s, want now+sendInviteTTL", res.ExpiresAt)
	}
	if len(db.invites) != 1 {
		t.Fatalf("rows = %d, want exactly 1 (expired deleted, one fresh inserted)", len(db.invites))
	}
	stored := db.invites[sendKey("acme", stubB1Tag("admin@acme.example"), "b2.org_admin")]
	if stored.token == "tok-stale" || stored.token == "" {
		t.Errorf("stored token = %q, want a fresh token (not the expired row's)", stored.token)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	wantURL := expectedSendAcceptURL("https://app.test", stored.token)
	if !strings.Contains(mail.calls[0].body, wantURL) {
		t.Errorf("body does not contain the fresh token's accept URL %q", wantURL)
	}
	if strings.Contains(mail.calls[0].body, "tok-stale") {
		t.Errorf("body leaks the expired token:\n%s", mail.calls[0].body)
	}
}

// Idempotency across runs: a second send for the same (slug, email)
// reuses the row the first send created — same token, still one row.
func TestSendInviteIdempotentAcrossRuns(t *testing.T) {
	db := newFakeSendDB()
	mail := &fakeMailer{}
	first, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("first send: %v", err)
	}
	second, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "ADMIN@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("second send: %v", err)
	}
	if first.Status != sendStatusCreated || second.Status != sendStatusReused {
		t.Errorf("statuses = %q then %q, want created then reused", first.Status, second.Status)
	}
	if first.ExpiresAt != second.ExpiresAt {
		t.Errorf("expiry moved between runs: %s vs %s", first.ExpiresAt, second.ExpiresAt)
	}
	if len(db.invites) != 1 {
		t.Fatalf("rows = %d, want exactly 1 across both runs", len(db.invites))
	}
	if len(mail.calls) != 2 {
		t.Fatalf("sends = %d, want 2 (one per run, same token)", len(mail.calls))
	}
	if mail.calls[0].body != mail.calls[1].body {
		t.Errorf("second run delivered a different body (token rotated):\n%s\nvs\n%s", mail.calls[0].body, mail.calls[1].body)
	}
}

// Insert race: our insert loses the email_lookup UNIQUE race
// (ON CONFLICT DO NOTHING → no row) — the winner's live row is
// re-read and reused, not failed.
func TestSendInviteInsertRaceReusesWinner(t *testing.T) {
	db := newFakeSendDB()
	db.conflictOnce = true
	mail := &fakeMailer{}
	res, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Status != sendStatusReused {
		t.Errorf("status = %q, want %q (winner reused after lost insert race)", res.Status, sendStatusReused)
	}
	if len(db.invites) != 1 {
		t.Fatalf("rows = %d, want exactly 1 (the winner's row)", len(db.invites))
	}
	wantURL := expectedSendAcceptURL("https://app.test", "tok-winner")
	if len(mail.calls) != 1 || !strings.Contains(mail.calls[0].body, wantURL) {
		t.Errorf("sends = %d, want 1 send carrying the winner token's accept URL %q", len(mail.calls), wantURL)
	}
}

func TestSendInviteWrongRoleUnreachable(t *testing.T) {
	db := newFakeSendDB()
	db.seed("acme", "admin@acme.example", "b2.org_member", "tok", sendTestNow.Add(24*time.Hour), []byte("ct:admin@acme.example"))
	mail := &fakeMailer{}
	// The member row is invisible to the role-pinned lookup, so
	// send-invite creates a fresh b2.org_admin invite instead.
	res, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Status != sendStatusCreated || res.Role != "b2.org_admin" {
		t.Errorf("result = %+v, want a created b2.org_admin invite", res)
	}
	if len(mail.calls) != 1 {
		t.Errorf("sends = %d, want 1", len(mail.calls))
	}
}

func TestSendInviteEmptyCiphertextLiveRow(t *testing.T) {
	db := newFakeSendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "tok", sendTestNow.Add(24*time.Hour), nil)
	mail := &fakeMailer{}
	_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	mustContain(t, err, "encrypted_email missing")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestSendInviteDecryptError(t *testing.T) {
	db := liveDB()
	mail := &fakeMailer{}
	_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, fakeEmailCipher{err: fmt.Errorf("transit down")}, mail, sendTestNow)
	mustContain(t, err, "decrypt recipient")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestSendInviteSendError(t *testing.T) {
	db := liveDB()
	mail := &fakeMailer{err: fmt.Errorf("smtp down")}
	_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	mustContain(t, err, "send invite email")
}

func TestSendInviteNilSeams(t *testing.T) {
	db := liveDB()
	mail := &fakeMailer{}
	cases := []struct {
		name string
		call func() error
	}{
		{"nil db", func() error {
			_, err := sendPendingInvite(context.Background(), nil, sendOpts("acme", "admin@acme.example"), stubB1Sealer{}, happyCipher(), mail, sendTestNow)
			return err
		}},
		{"nil blind", func() error {
			_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"), nil, happyCipher(), mail, sendTestNow)
			return err
		}},
		{"nil cipher (reuse path needs decrypt)", func() error {
			_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"), stubB1Sealer{}, nil, mail, sendTestNow)
			return err
		}},
		{"nil mailer", func() error {
			_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"), stubB1Sealer{}, happyCipher(), nil, sendTestNow)
			return err
		}},
		{"sealer error", func() error {
			_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"), stubB1Sealer{tagErr: fmt.Errorf("bao down")}, happyCipher(), mail, sendTestNow)
			return err
		}},
		{"empty tag", func() error {
			_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"), emptyTagSealer{}, happyCipher(), mail, sendTestNow)
			return err
		}},
		{"nil cipher (create path needs encrypt)", func() error {
			_, err := sendPendingInvite(context.Background(), newFakeSendDB(), sendOpts("acme", "admin@acme.example"), stubB1Sealer{}, nil, mail, sendTestNow)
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

func TestSendInviteInvalidOptions(t *testing.T) {
	db := liveDB()
	mail := &fakeMailer{}
	for _, opts := range []sendInviteOptions{
		{TenantSlug: "", Email: "admin@acme.example"},
		{TenantSlug: "acme", Email: ""},
		{TenantSlug: "acme", Email: "not-an-email"},
	} {
		if _, err := sendPendingInvite(context.Background(), db, opts, stubB1Sealer{}, happyCipher(), mail, sendTestNow); err == nil {
			t.Errorf("opts %+v: expected validation error, got nil", opts)
		}
	}
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestSendInviteEmptyTokenLiveRow(t *testing.T) {
	db := newFakeSendDB()
	db.seed("acme", "admin@acme.example", "b2.org_admin", "", sendTestNow.Add(24*time.Hour), []byte("ct:admin@acme.example"))
	mail := &fakeMailer{}
	_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	mustContain(t, err, "carries no token")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestSendInviteRoleMismatchDefense(t *testing.T) {
	// Even if a row somehow carries another role past the SQL
	// predicate, the Go-side check refuses it.
	db := newFakeSendDB()
	db.invites[sendKey("acme", stubB1Tag("admin@acme.example"), "b2.org_admin")] = &fakePendingInvite{
		id: "x", slug: "acme", role: "c.provider", token: "tok",
		expiresAt: sendTestNow.Add(24 * time.Hour), encryptedEmail: []byte("ct:admin@acme.example"),
	}
	mail := &fakeMailer{}
	_, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	mustContain(t, err, "is not b2.org_admin")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
}

func TestSendInviteRoleDefaultAbsentAccepted(t *testing.T) {
	// Absent --role (empty Role) defaults to b2.org_admin.
	db := newFakeSendDB()
	mail := &fakeMailer{}
	opts := sendOpts("acme", "admin@acme.example")
	opts.Role = ""
	res, err := sendPendingInvite(context.Background(), db, opts, stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Role != "b2.org_admin" {
		t.Errorf("role = %q, want b2.org_admin (default)", res.Role)
	}
	if len(db.invites) != 1 || len(mail.calls) != 1 {
		t.Errorf("rows=%d sends=%d, want 1/1", len(db.invites), len(mail.calls))
	}
}

func TestSendInviteRoleExplicitB2OrgAdminAccepted(t *testing.T) {
	db := newFakeSendDB()
	mail := &fakeMailer{}
	opts := sendOpts("acme", "admin@acme.example")
	opts.Role = "b2.org_admin"
	res, err := sendPendingInvite(context.Background(), db, opts, stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Role != "b2.org_admin" || res.Status != sendStatusCreated {
		t.Errorf("result = %+v, want created b2.org_admin", res)
	}
	if len(db.invites) != 1 || len(mail.calls) != 1 {
		t.Errorf("rows=%d sends=%d, want 1/1", len(db.invites), len(mail.calls))
	}
}

func TestSendInviteRoleRefused(t *testing.T) {
	for _, role := range []string{"c.provider", "c.consumer", "c.independent", "b1.platform_admin", "not-a-role", "b2.org_member", "b2.org_viewer"} {
		db := newFakeSendDB()
		mail := &fakeMailer{}
		opts := sendOpts("acme", "admin@acme.example")
		opts.Role = role
		_, err := sendPendingInvite(context.Background(), db, opts, stubB1Sealer{}, happyCipher(), mail, sendTestNow)
		if err == nil {
			t.Errorf("role %q: expected refusal error, got nil", role)
			continue
		}
		if !strings.Contains(err.Error(), "--role") {
			t.Errorf("role %q: error %q does not mention --role", role, err)
		}
		if len(db.invites) != 0 {
			t.Errorf("role %q: rows = %d, want 0 (refused before any write)", role, len(db.invites))
		}
		if len(mail.calls) != 0 {
			t.Errorf("role %q: sends = %d, want 0", role, len(mail.calls))
		}
	}
}

func TestSendInviteAcceptLinkUsesAdminAcceptPage(t *testing.T) {
	// B2-admin invite email must link to the admin accept page
	// (/accept/invite), never the TKT-050 provider path.
	db := liveDB()
	mail := &fakeMailer{}
	if _, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	body := mail.calls[0].body
	if !strings.Contains(body, "/accept/invite?token=tok-secret-123") {
		t.Errorf("body does not contain admin accept link /accept/invite?token=tok-secret-123:\n%s", body)
	}
	if !strings.Contains(body, expectedSendAcceptURL("https://app.test", "tok-secret-123")) {
		t.Errorf("body does not contain expected admin accept URL %q:\n%s", expectedSendAcceptURL("https://app.test", "tok-secret-123"), body)
	}
	if strings.Contains(body, "/providers/invite/accept") {
		t.Errorf("body contains provider accept path /providers/invite/accept:\n%s", body)
	}
}

var _ authz.BlindIndexer = stubB1Sealer{}
var _ emailCipher = fakeEmailCipher{}

// Tenant-derived origin: the tenant row provides the subdomain;
// with no explicit override the body uses the derived origin
// https://<subdomain>.<platform-domain>/accept/invite?token=.
func TestSendInviteTenantDerivedOriginFromSubdomain(t *testing.T) {
	usePlatformDomain(t, "platform.example.com")
	db := liveDB()
	db.seedTenant("acme", "acme", strPtr("https://www.ignored.example"))
	mail := &fakeMailer{}
	if _, err := sendPendingInvite(context.Background(), db, noOverrideOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	wantURL := "https://acme.platform.example.com/accept/invite?token=tok-secret-123"
	if !strings.Contains(mail.calls[0].body, wantURL) {
		t.Errorf("body does not contain tenant-derived accept URL %q:\n%s", wantURL, mail.calls[0].body)
	}
	if strings.Contains(mail.calls[0].body, "www.ignored.example") {
		t.Errorf("subdomain derivation must win over website fallback:\n%s", mail.calls[0].body)
	}
	if strings.Contains(mail.calls[0].body, "localhost") {
		t.Errorf("body must never carry a localhost link:\n%s", mail.calls[0].body)
	}
}

// Website fallback: the tenant row provides only a website
// (no subdomain); the body uses the website origin. The
// platform-domain seam is empty so subdomain derivation is
// unavailable, exercising the website path alone.
func TestSendInviteTenantDerivedOriginFromWebsiteOnly(t *testing.T) {
	usePlatformDomain(t, "")
	db := liveDB()
	db.seedTenant("acme", "", strPtr("https://www.acme-corp.example/about?x=1"))
	mail := &fakeMailer{}
	if _, err := sendPendingInvite(context.Background(), db, noOverrideOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	wantURL := "https://www.acme-corp.example/accept/invite?token=tok-secret-123"
	if !strings.Contains(mail.calls[0].body, wantURL) {
		t.Errorf("body does not contain website accept URL %q:\n%s", wantURL, mail.calls[0].body)
	}
}

// Fail closed: the tenant row has neither a usable subdomain
// base nor a website, and no override is given — non-zero
// exit, zero sends, zero rows.
func TestSendInviteNoOriginFailsClosed(t *testing.T) {
	usePlatformDomain(t, "")
	db := newFakeSendDB()
	db.seedTenant("acme", "", nil)
	mail := &fakeMailer{}
	_, err := sendPendingInvite(context.Background(), db, noOverrideOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow)
	mustContain(t, err, "fail-closed")
	if len(mail.calls) != 0 {
		t.Errorf("sends = %d, want 0", len(mail.calls))
	}
	if len(db.invites) != 0 {
		t.Errorf("rows = %d, want 0 (origin refusal must not write a pending row)", len(db.invites))
	}
}

// Explicit override wins over a tenant row that would derive a
// different origin.
func TestSendInviteExplicitOverrideWinsOverTenant(t *testing.T) {
	usePlatformDomain(t, "platform.example.com")
	db := liveDB()
	db.seedTenant("acme", "acme", nil)
	mail := &fakeMailer{}
	if _, err := sendPendingInvite(context.Background(), db, sendOpts("acme", "admin@acme.example"),
		stubB1Sealer{}, happyCipher(), mail, sendTestNow); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(mail.calls) != 1 {
		t.Fatalf("sends = %d, want exactly 1", len(mail.calls))
	}
	wantURL := expectedSendAcceptURL("https://app.test", "tok-secret-123")
	if !strings.Contains(mail.calls[0].body, wantURL) {
		t.Errorf("body does not contain the override accept URL %q:\n%s", wantURL, mail.calls[0].body)
	}
	if strings.Contains(mail.calls[0].body, "acme.platform.example.com") {
		t.Errorf("override must win over tenant derivation:\n%s", mail.calls[0].body)
	}
}

func TestSendInviteCmdWiring(t *testing.T) {
	db := liveDB()
	mail := &fakeMailer{}

	origBlind, origDB, origMail, origCipher := sendNewBlind, sendConnectDB, sendNewMailer, sendNewEmailCipher
	t.Cleanup(func() {
		sendNewBlind, sendConnectDB, sendNewMailer, sendNewEmailCipher = origBlind, origDB, origMail, origCipher
	})
	sendNewBlind = func() (authz.BlindIndexer, error) { return stubB1Sealer{}, nil }
	sendConnectDB = func(context.Context) (b1DB, func(), error) { return db, func() {}, nil }
	sendNewMailer = func() journey.EmailSender { return mail }
	sendNewEmailCipher = func() emailCipher { return happyCipher() }

	cmd := newSendInviteCmd()
	var outBuf, errBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--tenant-slug", "acme", "--email", "admin@acme.example", "--app-base-url", "https://app.test"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (stderr: %s)", err, errBuf.String())
	}
	out := outBuf.String()
	if !strings.Contains(out, "invite sent: tenant_slug=acme role=b2.org_admin status=reused expires_at=") {
		t.Errorf("stdout = %q, want the sent line", out)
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
