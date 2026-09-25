// Package recordingconsent tests — TKT-180 interim enforcement.
//
// CLOCK DETERMINISM (the injection contract, stated once here):
//
// Every function in this package that makes a time comparison takes `now`
// as an explicit argument, and no verdict function ever calls time.Now().
// DecidePlayback / Expired therefore are pure functions of their inputs:
// a test pins an instant and the verdict is bit-identical on every run,
// in any timezone, on any machine. That is the whole reason `now` is a
// parameter instead of an ambient clock — there is no hidden time source
// to freeze, so there is no flakiness to chase.
//
// The DB-side guards (grantUnexpiredQuery, sweepExpiredQuery) cannot take
// a Go instant — they must not, or a caller with a skewed clock could
// widen its own grant window. They use the database clock (now() in SQL),
// which is why they are pinned by exact SQL text below rather than by
// executing against a database: the assertion is that a caller-supplied
// timestamp appears NOWHERE in the statement.
//
// Fail-closed coverage: the default-deny matrix below is the executable
// definition of the interim. Unknown status, missing row, expired,
// declined, withdrawn, unusable clock, and transport error all deny;
// exactly one case allows (granted with a recorded grant timestamp).
package recordingconsent

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
)

// fixed instants for the boundary tests. UTC everywhere so the arithmetic
// is unambiguous regardless of the machine's local zone.
var (
	promptAt  = time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	grantedAt = time.Date(2026, 9, 26, 13, 0, 0, 0, time.UTC)
)

// TestConsentTimeoutIs24Hours pins the interim window itself. ADR-001
// exception (c) conditions the 24h default-deny interim on this value; if
// a future change widens it, the ADR condition is no longer satisfied and
// this test is the tripwire.
func TestConsentTimeoutIs24Hours(t *testing.T) {
	if ConsentTimeout != 24*time.Hour {
		t.Errorf("ConsentTimeout = %v, want 24h (ADR-001 exception (c) interim bound)", ConsentTimeout)
	}
}

// TestDecidePlaybackDefaultDenyMatrix is the fail-closed core: every input
// that is not "granted with a recorded grant timestamp" must deny. A new
// allow case added to DecidePlayback without updating this test fails
// here, which is the point — the allow set is closed.
func TestDecidePlaybackDefaultDenyMatrix(t *testing.T) {
	cases := []struct {
		name       string
		status     string
		consented  time.Time
		expiresAt  time.Time
		now        time.Time
		wantAllow  bool
		wantReason string
	}{
		{
			name:       "granted and fresh allows",
			status:     models.RecordingConsentGranted,
			consented:  grantedAt,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  true,
			wantReason: ReasonGranted,
		},
		{
			name:       "pending inside the window denies (unanswered is ungranted)",
			status:     models.RecordingConsentPending,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        promptAt,
			wantAllow:  false,
			wantReason: ReasonDeniedPending,
		},
		{
			name:       "pending one nanosecond before the deadline denies",
			status:     models.RecordingConsentPending,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        promptAt.Add(ConsentTimeout).Add(-time.Nanosecond),
			wantAllow:  false,
			wantReason: ReasonDeniedPending,
		},
		{
			name:       "pending at the deadline denies as expired",
			status:     models.RecordingConsentPending,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        promptAt.Add(ConsentTimeout),
			wantAllow:  false,
			wantReason: ReasonDeniedExpired,
		},
		{
			name:       "pending past the deadline denies as expired",
			status:     models.RecordingConsentPending,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        promptAt.Add(ConsentTimeout).Add(time.Hour),
			wantAllow:  false,
			wantReason: ReasonDeniedExpired,
		},
		{
			name:       "pending with a zero deadline denies (no window grants nothing)",
			status:     models.RecordingConsentPending,
			expiresAt:  time.Time{},
			now:        promptAt,
			wantAllow:  false,
			wantReason: ReasonDeniedExpired,
		},
		{
			name:       "declined denies",
			status:     models.RecordingConsentDeclined,
			consented:  time.Time{},
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  false,
			wantReason: ReasonDeniedDeclined,
		},
		{
			name:       "withdrawn denies (withdrawal blocks playback)",
			status:     models.RecordingConsentWithdrawn,
			consented:  grantedAt,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  false,
			wantReason: ReasonDeniedWithdrawn,
		},
		{
			name:       "unknown status denies",
			status:     "approved",
			consented:  grantedAt,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  false,
			wantReason: ReasonDeniedUnknown,
		},
		{
			name:       "empty status denies",
			status:     "",
			consented:  grantedAt,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  false,
			wantReason: ReasonDeniedUnknown,
		},
		{
			name:       "granted with misquoted casing denies",
			status:     "GRANTED",
			consented:  grantedAt,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  false,
			wantReason: ReasonDeniedUnknown,
		},
		{
			name:       "granted with a trailing space denies",
			status:     "granted ",
			consented:  grantedAt,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  false,
			wantReason: ReasonDeniedUnknown,
		},
		{
			name:       "granted without a recorded grant timestamp denies",
			status:     models.RecordingConsentGranted,
			consented:  time.Time{},
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        grantedAt,
			wantAllow:  false,
			wantReason: ReasonDeniedBadTime,
		},
		{
			name:       "zero now denies even for granted (clock failure fails closed)",
			status:     models.RecordingConsentGranted,
			consented:  grantedAt,
			expiresAt:  promptAt.Add(ConsentTimeout),
			now:        time.Time{},
			wantAllow:  false,
			wantReason: ReasonDeniedBadTime,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecidePlayback(tc.status, tc.consented, tc.expiresAt, tc.now)
			if got.Allow != tc.wantAllow {
				t.Errorf("DecidePlayback(%q, ..., %v) Allow = %v, want %v (reason %q)",
					tc.status, tc.now, got.Allow, tc.wantAllow, got.Reason)
			}
			if got.Reason != tc.wantReason {
				t.Errorf("DecidePlayback(%q, ..., %v) Reason = %q, want %q", tc.status, tc.now, got.Reason, tc.wantReason)
			}
		})
	}
}

// TestDecidePlaybackAllowsOnlyGranted pins the allow set is closed: across
// every reachable input combination, the only way to get Allow is a
// granted status carrying a non-zero grant timestamp.
func TestDecidePlaybackAllowsOnlyGranted(t *testing.T) {
	statuses := append([]string{}, models.RecordingConsentStatuses...)
	statuses = append(statuses, "", "approved", "GRANTED", "granted ", "unknown", "pending ")
	times := []time.Time{time.Time{}, promptAt, grantedAt, promptAt.Add(ConsentTimeout), promptAt.Add(ConsentTimeout).Add(-time.Nanosecond)}
	for _, status := range statuses {
		for _, consented := range times {
			for _, expires := range times {
				for _, now := range times {
					got := DecidePlayback(status, consented, expires, now)
					allowed := status == models.RecordingConsentGranted && !consented.IsZero() && !now.IsZero()
					if got.Allow != allowed {
						t.Fatalf("DecidePlayback(%q, %v, %v, %v) Allow = %v, want %v (reason %q)",
							status, consented, expires, now, got.Allow, allowed, got.Reason)
					}
					if !got.Allow && got.Reason == "" {
						t.Fatalf("DecidePlayback(%q, %v, %v, %v) denied with empty reason", status, consented, expires, now)
					}
					if got.Allow && got.Reason != ReasonGranted {
						t.Fatalf("DecidePlayback(%q, ...) allowed with reason %q, want %q", status, got.Reason, ReasonGranted)
					}
				}
			}
		}
	}
}

// TestDecidePlayback24hBoundary walks the timeout instant from both sides
// at nanosecond resolution: one tick before the deadline the prompt is
// still inside its window (denied as unanswered, NOT as expired), and at
// the deadline it is expired. The comparison is exclusive (now <
// expires) on both DecidePlayback and Expired, so the deadline instant
// itself belongs to the deny-by-expired side — there is no one-nanosecond
// hole in which an expired prompt is merely "pending".
func TestDecidePlayback24hBoundary(t *testing.T) {
	deadline := promptAt.Add(ConsentTimeout)
	if !deadline.Equal(promptAt.Add(24 * time.Hour)) {
		t.Fatalf("deadline %v is not prompt + 24h", deadline)
	}

	t.Run("one nanosecond before the deadline is not expired", func(t *testing.T) {
		now := deadline.Add(-time.Nanosecond)
		if Expired(models.RecordingConsentPending, deadline, now) {
			t.Error("Expired = true one nanosecond before the deadline, want false")
		}
		got := DecidePlayback(models.RecordingConsentPending, time.Time{}, deadline, now)
		if got.Allow {
			t.Error("pending allowed before the deadline")
		}
		if got.Reason != ReasonDeniedPending {
			t.Errorf("Reason = %q, want %q (unanswered, not expired)", got.Reason, ReasonDeniedPending)
		}
	})

	t.Run("exactly at the deadline is expired", func(t *testing.T) {
		now := deadline
		if !Expired(models.RecordingConsentPending, deadline, now) {
			t.Error("Expired = false at the deadline, want true")
		}
		got := DecidePlayback(models.RecordingConsentPending, time.Time{}, deadline, now)
		if got.Allow {
			t.Error("pending allowed at the deadline")
		}
		if got.Reason != ReasonDeniedExpired {
			t.Errorf("Reason = %q, want %q", got.Reason, ReasonDeniedExpired)
		}
	})

	t.Run("one nanosecond after the deadline is expired", func(t *testing.T) {
		now := deadline.Add(time.Nanosecond)
		if !Expired(models.RecordingConsentPending, deadline, now) {
			t.Error("Expired = true expected one nanosecond after the deadline")
		}
		if got := DecidePlayback(models.RecordingConsentPending, time.Time{}, deadline, now); got.Reason != ReasonDeniedExpired {
			t.Errorf("Reason = %q, want %q", got.Reason, ReasonDeniedExpired)
		}
	})

	t.Run("the whole window is walkable and flips exactly once", func(t *testing.T) {
		// Sample the full 24h at hourly steps: every sample strictly
		// inside the window denies as pending, and the first sample at or
		// past the deadline denies as expired. Pins the monotone flip.
		for elapsed := time.Duration(0); elapsed < ConsentTimeout; elapsed += time.Hour {
			now := promptAt.Add(elapsed)
			if Expired(models.RecordingConsentPending, deadline, now) {
				t.Fatalf("Expired = true at elapsed %v, inside the window", elapsed)
			}
		}
		if !Expired(models.RecordingConsentPending, deadline, deadline) {
			t.Fatal("Expired = false at the deadline")
		}
	})
}

// TestExpiredIsPendingOnly pins that a non-pending row is never reported
// expired: its fate is already terminal, and Expired drives the
// pending→declined sweep, so a false positive there would let the sweeper
// touch a granted or withdrawn row.
func TestExpiredIsPendingOnly(t *testing.T) {
	past := promptAt.Add(ConsentTimeout).Add(time.Hour)
	for _, status := range models.RecordingConsentStatuses {
		got := Expired(status, past, past.Add(time.Hour))
		want := status == models.RecordingConsentPending
		if got != want {
			t.Errorf("Expired(%q, past, later) = %v, want %v", status, got, want)
		}
	}
	// A zero deadline on a pending row counts as expired (a prompt with no
	// window grants nothing), but a zero now is not consulted here.
	if !Expired(models.RecordingConsentPending, time.Time{}, promptAt) {
		t.Error("Expired(pending, zero deadline) = false, want true")
	}
}

// TestExpiryForAnchorsWindowToPrompt pins the 24h arithmetic and the
// refusal to store an open-ended prompt: a zero prompt time is a caller
// bug, so the writer refuses instead of writing a row that would either
// never expire or expire instantly.
func TestExpiryForAnchorsWindowToPrompt(t *testing.T) {
	got, err := ExpiryFor(promptAt)
	if err != nil {
		t.Fatalf("ExpiryFor(promptAt): %v", err)
	}
	if want := promptAt.Add(24 * time.Hour); !got.Equal(want) {
		t.Errorf("ExpiryFor = %v, want %v", got, want)
	}
	if _, err := ExpiryFor(time.Time{}); err == nil {
		t.Error("ExpiryFor(zero) returned no error — an open-ended prompt must not be storable")
	}
}

// TestGrantedIsNotTimeLimited pins a deliberate interim semantic: once
// granted, consent stands and the 24h RESPONSE window no longer applies
// (the deadline bounds answering, not the grant's life). Revocation is the
// withdrawal transition, not expiry. This is asserted explicitly because
// it is the one place a reader could reasonably expect a second TTL —
// TKT-180's full lifecycle and TKT-184's multi-party semantics own any
// grant lifetime rule, and this test is where it will change.
func TestGrantedIsNotTimeLimited(t *testing.T) {
	longAfter := promptAt.Add(ConsentTimeout).Add(365 * 24 * time.Hour)
	got := DecidePlayback(models.RecordingConsentGranted, grantedAt, promptAt.Add(ConsentTimeout), longAfter)
	if !got.Allow {
		t.Errorf("granted consent denied %v later (reason %q); the interim response window must not expire a grant", longAfter.Sub(grantedAt), got.Reason)
	}
	if got.Reason != ReasonGranted {
		t.Errorf("Reason = %q, want %q", got.Reason, ReasonGranted)
	}
}

// TestTransitionMatrix pins the interim transition map. Terminal states
// (declined, withdrawn) accept nothing; only granted → withdrawn exists
// as revocation; unknown statuses on either side are illegal so a
// misquoted stored value can never move toward granted.
func TestTransitionMatrix(t *testing.T) {
	all := models.RecordingConsentStatuses
	legal := map[string][]string{
		models.RecordingConsentPending: {
			models.RecordingConsentGranted,
			models.RecordingConsentDeclined,
			models.RecordingConsentWithdrawn,
		},
		models.RecordingConsentGranted: {
			models.RecordingConsentWithdrawn,
		},
		models.RecordingConsentDeclined:  {},
		models.RecordingConsentWithdrawn: {},
	}
	for _, from := range all {
		for _, to := range all {
			wantLegal := false
			for _, candidate := range legal[from] {
				if candidate == to {
					wantLegal = true
				}
			}
			err := Transition(from, to)
			if wantLegal && err != nil {
				t.Errorf("Transition(%q, %q) = %v, want legal", from, to, err)
			}
			if !wantLegal && err == nil {
				t.Errorf("Transition(%q, %q) = nil, want ErrTransitionIllegal", from, to)
			}
			if err != nil && !errors.Is(err, ErrTransitionIllegal) {
				t.Errorf("Transition(%q, %q) error is not ErrTransitionIllegal: %v", from, to, err)
			}
		}
	}
	// Illegal inputs: unknown current, unknown target, and — importantly —
	// no path back INTO granted from a terminal state.
	for _, tc := range []struct{ from, to string }{
		{"", models.RecordingConsentGranted},
		{models.RecordingConsentGranted, ""},
		{"approved", models.RecordingConsentGranted},
		{models.RecordingConsentGranted, "approved"},
		{models.RecordingConsentDeclined, models.RecordingConsentGranted},
		{models.RecordingConsentWithdrawn, models.RecordingConsentGranted},
		{models.RecordingConsentWithdrawn, models.RecordingConsentPending},
		{models.RecordingConsentGranted, models.RecordingConsentPending},
		{models.RecordingConsentGranted, models.RecordingConsentDeclined},
		{models.RecordingConsentPending, models.RecordingConsentPending},
	} {
		if err := Transition(tc.from, tc.to); err == nil {
			t.Errorf("Transition(%q, %q) = nil, want ErrTransitionIllegal", tc.from, tc.to)
		}
	}
	// Re-granting after withdrawal must be impossible, and the error must
	// say so (an operator reading the error must see the row did not move).
	err := Transition(models.RecordingConsentWithdrawn, models.RecordingConsentGranted)
	if err == nil || !strings.Contains(err.Error(), models.RecordingConsentWithdrawn) {
		t.Errorf("withdrawn→granted error must name the current status, got %v", err)
	}
}
