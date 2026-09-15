// Noop email sender (TKT-099): invite (and future notification)
// delivery goes through the EmailSender interface whose default is a
// console-print noop — delivery is wired, observable in dev, and
// swappable for SMTP/SES later without touching call sites.
//
// Env gate + log-level/redaction rule (owner's recorded choice):
//
//   - Default-on in dev: NewNoopEmailSenderFromEnv returns the
//     printing noop unless explicitly disabled.
//   - Disabled (silent, drop-and-nil) when CSPRNG_EMAIL_NOOP is
//     0/false/off/no.
//   - Prod profile (CSPRNG_ENV or APP_ENV == "production") returns the
//     silent sender UNLESS CSPRNG_EMAIL_NOOP_FORCE=1 is set — invite
//     tokens are bearer credentials and must never print at info (or
//     anywhere) in prod logs. See TKT-070 credential-adjacency
//     discipline: console token printing is dev-ergonomics by explicit
//     user request only.
//   - The token NEVER leaves toward an API response (token-free
//     InvitationView contract holds); it appears only in the
//     server-side printed body.
//
// Out of scope (follow-ups): real SMTP/SES/vendor transport (this
// interface is the seam), T4 completion notice (needs admin_email
// persistence first), B1 grant notice, SMS channel, templates/HTML,
// retry/bounce.
package journey

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
)

// DefaultInviteAcceptPath mirrors the web T2→P1 invite-link contract
// (apps/web/src/lib/tenant-journey/invite-link.ts
// PROVIDER_INVITE_ACCEPT_PATH). Core cannot import TS, so this Go
// constant pins the same route: if TKT-050 picks a different path,
// both constants follow it (record the change in both tickets).
const DefaultInviteAcceptPath = "/providers/invite/accept"

// DefaultInviteAppBaseURL is the dev fallback origin the accept URL
// is built on when neither Config.InviteAppBaseURL nor
// CSPRNG_APP_BASE_URL is set.
const DefaultInviteAppBaseURL = "http://localhost:3000"

// EmailSender is the delivery seam. Minimal shape by design:
// to/subject/body, plain text. The caller embeds any link (e.g. the
// invite accept URL with token) in the body — no invite-specific
// parameter, so T4/B1 follow-ups reuse this interface unchanged.
type EmailSender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// NoopEmailSender is the console-print default: it writes the email
// (to, subject, plain-text body incl. the token-bearing accept URL)
// to Out (os.Stdout when nil) and returns the write error, if any.
// Dev-only per the redaction rule above — never wire it in prod.
type NoopEmailSender struct {
	// Out receives the printed email. Nil selects os.Stdout.
	// Tests inject a buffer to capture output.
	Out io.Writer
}

// Send implements EmailSender.
func (m *NoopEmailSender) Send(_ context.Context, to, subject, body string) error {
	out := m.Out
	if out == nil {
		out = os.Stdout
	}
	_, err := fmt.Fprintf(out, "[invite-email debug] to=%s subject=%q\n%s\n", to, subject, body)
	return err
}

// SilentEmailSender drops every email and returns nil. It is the
// env-gate fallback (explicit disable, or prod profile without
// force) — delivery off, issuance unaffected.
type SilentEmailSender struct{}

// Send implements EmailSender.
func (SilentEmailSender) Send(_ context.Context, _, _, _ string) error { return nil }

// NewNoopEmailSenderFromEnv resolves the default sender behind
// config (see the env gate + redaction rule in the package header).
func NewNoopEmailSenderFromEnv() EmailSender {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CSPRNG_EMAIL_NOOP"))) {
	case "0", "false", "off", "no":
		return SilentEmailSender{}
	}
	if isProdProfile() && strings.TrimSpace(os.Getenv("CSPRNG_EMAIL_NOOP_FORCE")) != "1" {
		return SilentEmailSender{}
	}
	return &NoopEmailSender{}
}

// isProdProfile reports whether the process runs under a prod
// profile, where token printing is forbidden.
func isProdProfile() bool {
	for _, key := range []string{"CSPRNG_ENV", "APP_ENV"} {
		if strings.ToLower(strings.TrimSpace(os.Getenv(key))) == "production" {
			return true
		}
	}
	return false
}

// InviteAcceptURL builds the token-bearing landing link:
// <base><DefaultInviteAcceptPath>?token=<url-escaped token>.
// Empty baseURL selects DefaultInviteAppBaseURL.
func InviteAcceptURL(baseURL, token string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = DefaultInviteAppBaseURL
	}
	return base + DefaultInviteAcceptPath + "?token=" + url.QueryEscape(token)
}

// inviteAppBaseURL resolves the accept-link origin: explicit
// Config.InviteAppBaseURL first, then CSPRNG_APP_BASE_URL, then the
// dev fallback. Config-first keeps the domain pure and tests
// deterministic; env covers deploy without code change.
func (s *Service) inviteAppBaseURL() string {
	if s != nil && strings.TrimSpace(s.Cfg.InviteAppBaseURL) != "" {
		return strings.TrimSpace(s.Cfg.InviteAppBaseURL)
	}
	if v := strings.TrimSpace(os.Getenv("CSPRNG_APP_BASE_URL")); v != "" {
		return v
	}
	return DefaultInviteAppBaseURL
}

// mailer returns the configured sender, defaulting to the env-gated
// noop (nil-safe like provisioner(): existing constructors and
// tests keep working without changes).
func (s *Service) mailer() EmailSender {
	if s != nil && s.Mail != nil {
		return s.Mail
	}
	return NewNoopEmailSenderFromEnv()
}
