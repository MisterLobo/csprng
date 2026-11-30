package authz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeRedemptionStore is the in-memory RedemptionTokenStore.
type fakeRedemptionStore struct {
	rows map[string]*RedemptionTokenRecord
}

func (f *fakeRedemptionStore) FindTokenByHash(_ context.Context, hash string) (*RedemptionTokenRecord, error) {
	rec, ok := f.rows[hash]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (f *fakeRedemptionStore) ConsumeToken(_ context.Context, hash string, now time.Time) error {
	rec, ok := f.rows[hash]
	if !ok {
		return errors.New("fake: no such token")
	}
	at := now
	rec.ConsumedAt = &at
	return nil
}

func redemptionFixture(t *testing.T, now time.Time) (*fakeRedemptionStore, *[]string) {
	t.Helper()
	store := &fakeRedemptionStore{rows: map[string]*RedemptionTokenRecord{}}
	oldStore, oldNow := ProviderRedemptionStore, redemptionNow
	ProviderRedemptionStore = store
	redemptionNow = func() time.Time { return now }
	var logs []string
	oldLog := redemptionLog
	redemptionLog = func(e string) { logs = append(logs, e) }
	t.Cleanup(func() {
		ProviderRedemptionStore, redemptionNow, redemptionLog = oldStore, oldNow, oldLog
	})
	return store, &logs
}

var redemptionClock = time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)

// AC5 — Single-use: the second use of the same token is refused.
func TestRedeemProviderSubmissionSingleUse(t *testing.T) {
	store, _ := redemptionFixture(t, redemptionClock)
	store.rows["hash-good"] = &RedemptionTokenRecord{
		SubmissionKey: "key-1", EmailLookup: "tag-1", TokenHash: "hash-good",
		ExpiresAt: redemptionClock.Add(168 * time.Hour),
	}
	if err := RedeemProviderSubmission(context.Background(), "hash-good"); err != nil {
		t.Fatalf("first redeem: %v", err)
	}
	if err := RedeemProviderSubmission(context.Background(), "hash-good"); err == nil {
		t.Fatal("second redeem: want a refusal, got nil")
	}
}

// AC6 — Generic shape: used, expired, and unknown tokens return the
// same generic error with no distinction.
func TestRedeemProviderSubmissionGenericShape(t *testing.T) {
	store, _ := redemptionFixture(t, redemptionClock)
	consumed := redemptionClock.Add(-time.Hour)
	store.rows["hash-used"] = &RedemptionTokenRecord{
		TokenHash: "hash-used", ExpiresAt: redemptionClock.Add(time.Hour), ConsumedAt: &consumed,
	}
	store.rows["hash-expired"] = &RedemptionTokenRecord{
		TokenHash: "hash-expired", ExpiresAt: redemptionClock.Add(-time.Hour),
	}
	ctx := context.Background()
	errUsed := RedeemProviderSubmission(ctx, "hash-used")
	errExpired := RedeemProviderSubmission(ctx, "hash-expired")
	errUnknown := RedeemProviderSubmission(ctx, "hash-unknown")
	for name, err := range map[string]error{"used": errUsed, "expired": errExpired, "unknown": errUnknown} {
		if !errors.Is(err, ErrInvitationNotFound) {
			t.Errorf("%s: want ErrInvitationNotFound, got %v", name, err)
		}
	}
	if errUsed.Error() != errExpired.Error() || errExpired.Error() != errUnknown.Error() {
		t.Errorf("generic shapes differ: %v / %v / %v", errUsed, errExpired, errUnknown)
	}
}

// TKT-331i — The record variant returns the redeemed row so the
// caller binds the anchor identity to the token row's
// email_lookup; rows with no email_lookup refuse generically.
func TestRedeemProviderSubmissionRecordReturnsBinding(t *testing.T) {
	store, _ := redemptionFixture(t, redemptionClock)
	store.rows["hash-good"] = &RedemptionTokenRecord{
		SubmissionKey: "key-1", EmailLookup: "tag-1", TokenHash: "hash-good",
		ExpiresAt: redemptionClock.Add(168 * time.Hour),
	}
	rec, err := RedeemProviderSubmissionRecord(context.Background(), store, "hash-good")
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if rec == nil || rec.EmailLookup != "tag-1" || rec.SubmissionKey != "key-1" {
		t.Fatalf("record = %+v, want the token row's binding", rec)
	}
	if store.rows["hash-good"].ConsumedAt == nil {
		t.Fatal("redeem did not consume the token")
	}
	// Second call refuses (single-use) and returns no record.
	if _, err := RedeemProviderSubmissionRecord(context.Background(), store, "hash-good"); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("second redeem: want generic refusal, got %v", err)
	}
}

// TKT-331i — A row with no email_lookup cannot bind an anchor
// identity and refuses with the same generic shape.
func TestRedeemProviderSubmissionRecordRefusesUnbindable(t *testing.T) {
	store, _ := redemptionFixture(t, redemptionClock)
	store.rows["hash-unbindable"] = &RedemptionTokenRecord{
		TokenHash: "hash-unbindable", ExpiresAt: redemptionClock.Add(168 * time.Hour),
	}
	rec, err := RedeemProviderSubmissionRecord(context.Background(), store, "hash-unbindable")
	if !errors.Is(err, ErrInvitationNotFound) || rec != nil {
		t.Fatalf("unbindable redeem = (%+v, %v), want (nil, ErrInvitationNotFound)", rec, err)
	}
	if store.rows["hash-unbindable"].ConsumedAt != nil {
		t.Fatal("refused redeem consumed the token")
	}
}

// AC11 — The emitted redemption log event carries no token= substring.
func TestRedeemProviderSubmissionLogStripsToken(t *testing.T) {
	store, logs := redemptionFixture(t, redemptionClock)
	store.rows["hash-good"] = &RedemptionTokenRecord{
		TokenHash: "hash-good", EmailLookup: "tag-1", ExpiresAt: redemptionClock.Add(168 * time.Hour),
	}
	if err := RedeemProviderSubmission(context.Background(), "hash-good"); err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if len(*logs) == 0 {
		t.Fatal("no log event emitted, want one token-stripped event")
	}
	for _, e := range *logs {
		if strings.Contains(e, "token=") {
			t.Errorf("log event carries a live token= value: %q", e)
		}
	}
}
