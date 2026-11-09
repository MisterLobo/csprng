// Approval-send unit (ADR-040 D7 Step 2, TKT-331f).
//
// SendApprovalLink is the link's origin: post-approval, pre-click.
// It runs BEFORE the D4 release transaction deletes the pending
// row and never consumes that row. Inside one logical transaction
// it (a) reads the pending record by submission_key and requires
// pending_review — a rejected or consumed record is a no-op, never
// a send; (b) decrypts encrypted_email at the SMTP boundary via
// the Service.DecryptEmail seam (production: TransitClient
// .DecryptEmail, openbao/email_encrypt.go) and discards plaintext;
// (c) mints exactly one redemption token row (32B crypto/rand
// base64url via Config.newToken, SHA-256 hex token_hash, expiry
// mint + 168h, copying submission_key/email_lookup only — no
// requirement_set_key, which the pending record remains the sole
// carrier of); (d) composes the link via InviteAcceptURL and sends
// via the mailer; (e) commits.
//
// Failure is fail-closed: a decrypt failure or an SMTP Send error
// aborts before any commit — no token row retained, no plaintext
// fallback, the submission stays pending_review. This is modelled
// as stage-then-commit: rotation (consumed_at on prior unconsumed
// rows) and the fresh-row insert happen in one CommitApprovalToken
// call AFTER a successful send, so a failed send rolls back by
// never committing. Duplicate send is rotation, never parallel
// validity: the commit consumes every prior unconsumed row for the
// submission_key in the same step that inserts the one fresh row.
//
// The bare token is never persisted and never logged. Log events
// pass through stripTokenFromLog before write. The ONE caller that
// receives the bare token back is the empty-set automatic-release
// path (user ruling, TKT-331 parent): SendApprovalLink returns it
// so SubmitEvidence can carry it in the SAME response — the
// plaintext lives only in that call's scope, between the send and
// the response construction, and is committed to the store as a
// hash only. Every other caller discards it (the email is the
// delivery).
package journey

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// approvalTokenTTL is the pinned redemption-token lifetime (ADR-040
// D7 Step 1): 168h, the DefaultInviteTTL value.
const approvalTokenTTL = 168 * time.Hour

// PendingSubmission is the approval-send read shape of one
// ProviderEvidenceSubmission row (models.ProviderEvidenceSubmission,
// TKT-331a). Only the columns the send unit reads are carried.
type PendingSubmission struct {
	SubmissionKey  string
	EmailLookup    string
	EncryptedEmail []byte
	Status         string
}

// ApprovalSubmissionStore reads the pending record for approval-send.
type ApprovalSubmissionStore interface {
	FindPendingSubmission(ctx context.Context, submissionKey string) (*PendingSubmission, error)
}

// ApprovalToken is the staged redemption-token row (models.
// ProviderRedemptionToken, TKT-331e): hash only, never plaintext.
type ApprovalToken struct {
	SubmissionKey string
	EmailLookup   string
	TokenHash     string
	ExpiresAt     time.Time
	ConsumedAt    *time.Time
}

// ApprovalTokenStore commits the rotation + fresh-row insert as one
// step, and lists minted rows for tests/production parity checks.
type ApprovalTokenStore interface {
	// CommitApprovalToken sets consumed_at = now on every prior
	// unconsumed row for token.SubmissionKey, then inserts token
	// with consumed_at NULL. Called only after a successful send.
	CommitApprovalToken(ctx context.Context, token ApprovalToken, now time.Time) error
	// TokensForSubmission returns copies of the rows minted for a
	// submission_key (test seam; production parity check).
	TokensForSubmission(ctx context.Context, submissionKey string) ([]ApprovalToken, error)
}

// stripTokenFromLog removes any token= bearer value from a log
// event (ADR-040 URL posture: the query-string bearer is never
// logged at any layer). It is the last step before every log write
// in this file.
func stripTokenFromLog(event string) string {
	for {
		i := strings.Index(event, "token=")
		if i < 0 {
			return event
		}
		end := i + len("token=")
		for end < len(event) && event[end] != ' ' && event[end] != '&' && event[end] != '"' && event[end] != '\'' {
			end++
		}
		event = event[:i] + "token" + event[end:]
	}
}

// emitApprovalLog writes one token-stripped log event.
func (s *Service) emitApprovalLog(event string) {
	event = stripTokenFromLog(event)
	if s != nil && s.approvalLog != nil {
		s.approvalLog(event)
		return
	}
	fmt.Fprintln(os.Stderr, event)
}

// SendApprovalLink implements the D7 Step 2 approval-send unit.
// A submission_key that names no pending_review record is a no-op
// (empty token, nil error, no send, no token). A decrypt or SMTP
// failure aborts with an error and retains no token row
// (fail-closed). On success it returns the minted bare token —
// the auto-release caller carries it in its response; other
// callers discard it.
func (s *Service) SendApprovalLink(ctx context.Context, submissionKey string) (string, error) {
	if s == nil || s.ApprovalSubmissions == nil || s.ApprovalTokens == nil {
		return "", errors.New("journey: approval-send store unavailable")
	}
	pending, err := s.ApprovalSubmissions.FindPendingSubmission(ctx, submissionKey)
	if err != nil {
		return "", fmt.Errorf("journey: approval-send read pending: %w", err)
	}
	if pending == nil || pending.Status != "pending_review" {
		// Rejected or already-consumed record: no-op, never a send.
		return "", nil
	}
	if len(pending.EncryptedEmail) == 0 {
		// Fail-closed: no ciphertext, no send, no plaintext fallback.
		return "", errors.New("journey: approval-send missing encrypted_email")
	}
	// Decrypt at the SMTP boundary only; plaintext is discarded
	// after Send and never cached or logged.
	recipient, err := s.decryptEmail(ctx, string(pending.EncryptedEmail))
	if err != nil {
		s.emitApprovalLog("approval-send decrypt failed submission_key=" + submissionKey)
		return "", fmt.Errorf("journey: approval-send decrypt: %w", err)
	}
	token, err := s.Cfg.newToken()
	if err != nil {
		return "", fmt.Errorf("journey: approval-send mint token: %w", err)
	}
	now := s.clock()
	sum := sha256.Sum256([]byte(token))
	row := ApprovalToken{
		SubmissionKey: pending.SubmissionKey,
		EmailLookup:   pending.EmailLookup,
		TokenHash:     hex.EncodeToString(sum[:]),
		ExpiresAt:     now.Add(approvalTokenTTL),
	}
	acceptURL := InviteAcceptURL(s.inviteAppBaseURL(), token)
	body := "Accept your invitation:\n" + acceptURL + "\n\n" +
		"This link expires on " + row.ExpiresAt.UTC().Format(time.RFC3339) + ".\n"
	if err := s.mailer().Send(ctx, recipient, "Invitation to join", body); err != nil {
		s.emitApprovalLog("approval-send send failed submission_key=" + submissionKey)
		return "", fmt.Errorf("journey: approval-send send: %w", err)
	}
	// Commit: rotation consumes prior unconsumed rows and the one
	// fresh row lands, atomically per the store contract. A store
	// error here surfaces fail-closed; the email already sent is
	// retryable via rotation re-issue.
	if err := s.ApprovalTokens.CommitApprovalToken(ctx, row, now); err != nil {
		return "", fmt.Errorf("journey: approval-send commit: %w", err)
	}
	s.emitApprovalLog("approval-send sent submission_key=" + submissionKey + " link=" + acceptURL)
	return token, nil
}
