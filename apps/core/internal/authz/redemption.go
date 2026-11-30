// Provider-submission redemption (ADR-040 D7 Step 1, TKT-331f).
//
// RedeemProviderSubmission is the server-side single-use redemption
// of one provider_redemption_tokens row (TKT-331e store). The
// caller presents the token hash; the bare token never reaches this
// layer. A row is redeemable only when consumed_at IS NULL and
// expires_at is strictly after the redemption instant; on success
// consumed_at = now() is set in the same step (the store contract),
// mirroring MarkTenantInvitationAccepted. Every failure — unknown
// hash, already-used, expired — returns the one generic shape
// ErrInvitationNotFound (precedent tenant_identity.go:752-787), so
// no caller can distinguish used from expired from unknown. Purpose
// is bound structurally: this table mints exactly one purpose
// (provider-invite-accept) and no other consumer reads it.
//
// Seams (package-level, test-settable; nil store fails closed with
// the generic shape): ProviderRedemptionStore is the token store,
// redemptionNow is the clock, redemptionLog receives the
// token-stripped redemption event (nil selects stderr).
package authz

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// RedemptionTokenRecord is the redemption read shape of one
// ProviderRedemptionToken row (models.ProviderRedemptionToken).
type RedemptionTokenRecord struct {
	SubmissionKey string
	EmailLookup   string
	TokenHash     string
	ExpiresAt     time.Time
	ConsumedAt    *time.Time
}

// RedemptionTokenStore is the redemption seam over the token table.
type RedemptionTokenStore interface {
	FindTokenByHash(ctx context.Context, tokenHash string) (*RedemptionTokenRecord, error)
	// ConsumeToken sets consumed_at = now on the row named by
	// tokenHash. Called only for a row already validated as
	// unconsumed and unexpired.
	ConsumeToken(ctx context.Context, tokenHash string, now time.Time) error
}

var (
	// ProviderRedemptionStore is the redemption token store. Nil
	// fails every redemption closed with ErrInvitationNotFound.
	ProviderRedemptionStore RedemptionTokenStore
	// redemptionNow is the redemption clock (default time.Now).
	redemptionNow = time.Now
	// redemptionLog receives token-stripped redemption events
	// (nil selects stderr). Tests capture it.
	redemptionLog func(string)
)

// stripRedemptionToken removes any token= bearer value from a log
// event (ADR-040 URL posture: the query-string bearer is never
// logged at any layer).
func stripRedemptionToken(event string) string {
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

func emitRedemptionLog(event string) {
	event = stripRedemptionToken(event)
	if redemptionLog != nil {
		redemptionLog(event)
		return
	}
	fmt.Fprintln(os.Stderr, event)
}

// RedeemProviderSubmission redeems one token hash, single-use.
// tokenHash is the SHA-256 hex of the bare token (the server-side
// comparison value). Success sets consumed_at and returns nil;
// every failure returns ErrInvitationNotFound.
func RedeemProviderSubmission(ctx context.Context, tokenHash string) error {
	_, err := RedeemProviderSubmissionRecord(ctx, ProviderRedemptionStore, tokenHash)
	return err
}

// RedeemProviderSubmissionRecord is RedeemProviderSubmission with
// the redeemed row returned, so the caller can bind its
// email_lookup (ADR-040 D7 Step 1: the anchor identity minted by
// the ceremony binds the token row's email copy, never a
// caller-supplied one). The store is explicit (not the package
// seam) so a tenant-scoped caller passes its tenant-handle store
// — the tenant match is then structural (the row is looked up
// inside the attached tenant's schema). Every failure — nil store,
// empty hash, unknown hash, already-used, expired, consume error,
// empty email_lookup — returns ErrInvitationNotFound and the
// identical generic shape; success sets consumed_at and returns
// the record.
func RedeemProviderSubmissionRecord(ctx context.Context, store RedemptionTokenStore, tokenHash string) (*RedemptionTokenRecord, error) {
	now := redemptionNow()
	if store == nil || tokenHash == "" {
		emitRedemptionLog("redemption refused link=" + tokenHash)
		return nil, ErrInvitationNotFound
	}
	rec, err := store.FindTokenByHash(ctx, tokenHash)
	if err != nil || rec == nil || rec.ConsumedAt != nil || !rec.ExpiresAt.After(now) || rec.EmailLookup == "" {
		// One generic shape for unknown, used, expired, and
		// unbindable rows: no distinction is observable to
		// the caller. The empty email_lookup refusal is
		// fail-closed: redemption cannot proceed without the
		// binding source (auto_release deviation note).
		emitRedemptionLog("redemption refused link=" + tokenHash)
		return nil, ErrInvitationNotFound
	}
	if err := store.ConsumeToken(ctx, tokenHash, now); err != nil {
		emitRedemptionLog("redemption refused link=" + tokenHash)
		return nil, ErrInvitationNotFound
	}
	emitRedemptionLog("redemption ok link=" + tokenHash)
	return rec, nil
}
