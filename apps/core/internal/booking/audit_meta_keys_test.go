package booking

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/csprng/core/internal/audit"
)

// TKT-188d S4-D2: the closed `*-at` / `*-count` metadata enumeration, and the
// proof that it is closed.
//
// # WHY THE PROOF IS ABOUT CLOSENESS AND NOT MEMBERSHIP
//
// TKT-150:60 (H2) requires "`*-at`/`*-count` explicit enumeration, NO OPEN
// CATEGORIES". A test that only checks "the keys I named are allowed" would
// pass for a rule that allows anything ending in `-at`, which is the failure
// the requirement exists to prevent: a pattern rule turns a typo in one call
// site into a signed audit row nobody reviewed. So the tests below assert the
// NEGATIVE direction first — a plausible-but-unenumerated key is refused — and
// only then that the enumerated ones are accepted.

// TestAuditMetaKeys_EnumerationIsClosedNoOpenCategories is the core-4-shaped
// assertion for H2, in both directions.
func TestAuditMetaKeys_EnumerationIsClosedNoOpenCategories(t *testing.T) {
	t.Run("the suffix is never the rule", func(t *testing.T) {
		// Four keys that LOOK like members of the families and are not: one
		// invented timestamp, one invented count, and the two near-misses a
		// plausible-but-wrong implementation would use (`_at` rather than
		// `-at`, and a bare `count`).
		for _, key := range []string{
			"expired_at", "confirmed-at", "retry_count", "attempt-count",
			"seat_count", "lag_at", "hold_expires_at", "sampledAt",
		} {
			if IsAuditAtKey(key) || IsAuditCountKey(key) || IsAuditMetadataKey(key) {
				t.Errorf("%q is accepted; only the enumerated names may be", key)
			}
			if err := ValidateAuditMetadataKey(key); err == nil {
				t.Errorf("ValidateAuditMetadataKey(%q) = nil, want a refusal", key)
			}
			// And the REAL emitter refuses it too, which is the half that
			// matters: this package's mirror and the sink's own rule agree.
			logger := &recordingAuditLogger{}
			err := audit.EmitBookingTransition(context.Background(), logger, audit.TransitionParams{
				Action: audit.ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
				Kid: fixtureTid, Sub: "stripe-webhook", ResourceID: NewBookingID(),
				Metadata: map[string]any{
					AuditKeyTid: fixtureTid, AuditKeyFromState: "PENDING",
					AuditKeyToState: "HELD", AuditKeyTrigger: "payment_intent.succeeded",
					key: "2026-10-04T09:00:00Z",
				},
			})
			if err == nil {
				t.Errorf("internal/audit accepted the unenumerated key %q; the enumeration is open", key)
			}
			if len(logger.calls) != 0 {
				t.Errorf("%q produced %d Log calls despite being refused", key, len(logger.calls))
			}
		}
	})

	t.Run("the enumeration is non-empty, sorted, unique and closed", func(t *testing.T) {
		at, counts := AuditAtKeys(), AuditCountKeys()
		if len(at) == 0 || len(counts) == 0 {
			t.Fatalf("the enumeration is empty (at=%v count=%v); H2's deferral asked for names, not a blank set",
				at, counts)
		}
		for _, set := range [][]string{at, counts} {
			if !sort.StringsAreSorted(set) {
				t.Errorf("%v is not sorted; the handoff pastes this list verbatim", set)
			}
			seen := map[string]bool{}
			for _, key := range set {
				if seen[key] {
					t.Errorf("%q is listed twice", key)
				}
				seen[key] = true
			}
		}
		// The two families never overlap, and neither overlaps the base
		// allowlist: a key in two sets would have two homes and one rule.
		for _, key := range at {
			if IsAuditCountKey(key) {
				t.Errorf("%q is in both families", key)
			}
		}
		for _, key := range AuditMetadataKeys() {
			if key != AuditKeyTid && key != AuditKeyFromState &&
				key != AuditKeyToState && key != AuditKeyTrigger &&
				!IsAuditAtKey(key) && !IsAuditCountKey(key) {
				t.Errorf("%q is in the union but in no family", key)
			}
		}
	})

	t.Run("every enumerated key is a legal metadata name", func(t *testing.T) {
		for _, key := range AuditMetadataKeys() {
			if key == "" {
				t.Error("an empty key is enumerated")
			}
			if key != strings.ToLower(key) {
				t.Errorf("%q is not lower-case", key)
			}
			if strings.ContainsAny(key, " :-@./") {
				t.Errorf("%q carries a separator or punctuation", key)
			}
			// Neither of the mirrored never-lists may be hit: an enumerated key
			// that the sink refuses would be dead on arrival.
			if auditKeyIsForbidden(key) {
				t.Errorf("%q is on a never-list (authority/PII/signer material)", key)
			}
			if err := ValidateAuditMetadataKey(key); err != nil {
				t.Errorf("ValidateAuditMetadataKey(%q) = %v", key, err)
			}
		}
	})

	t.Run("the mirrored never-lists still cover this package's own vocabulary", func(t *testing.T) {
		// The mirror is only worth having if it matches the sink's list. These
		// are the keys internal/audit rejects today; if it widens or narrows,
		// one of these assertions fails and the comment in audit_meta_keys.go
		// gets corrected rather than quietly drifting.
		for _, key := range []string{
			"cancelled_by", "cancelledBy", "provider_id", "org_id", "kid", "signer_kid",
			"tenant_slug", "tenant_id", "idempotency_key", "amount_cents", "actor_ip",
			"session_id", "reason",
		} {
			if !auditKeyIsForbidden(key) {
				t.Errorf("%q is not on this package's mirrored never-list", key)
			}
			if IsAuditMetadataKey(key) {
				t.Errorf("%q is enumerated AND forbidden", key)
			}
		}
		// And the PII families, as substrings.
		for _, key := range []string{"consumer_name", "customer_email", "contact_phone", "dealer_notes"} {
			if !auditKeyIsForbidden(key) {
				t.Errorf("%q is not caught by a mirrored PII family", key)
			}
		}
	})
}

// TestAuditMetaKeys_SamplingKeysAreNamedButNotEmitted is the half of S4-D2 that
// stops "named" from quietly becoming "emitted with a guessed value".
//
// The sampling-provenance keys describe a RETAINED SAMPLE, and this package
// never produces one: sampling happens in the audit sink, which is the component
// that sees the allowed-hit stream. So every one of them must be ABSENT from
// every record this package emits — and the test walks the whole seam table to
// prove it, rather than asserting the absence of a constant.
func TestAuditMetaKeys_SamplingKeysAreNamedButNotEmitted(t *testing.T) {
	samplingKeys := []string{
		AuditKeySampledAt,
		AuditKeySampleWindowStartAt,
		AuditKeySampleWindowEndAt,
		AuditKeySampleEveryCount,
		AuditKeyAggregatedEventCount,
	}
	for _, tc := range seamCases(t, nil) {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			f := newContentionFixture(t)
			if err := tc.drive(t, f); err != nil {
				t.Fatalf("the path did not perform its transition: %v", err)
			}
			for _, ev := range f.audit.all() {
				for _, key := range samplingKeys {
					if _, ok := ev.Metadata[key]; ok {
						t.Errorf("this package emitted the sampling key %q; sampling is the SINK's to record", key)
					}
				}
			}
		})
	}
	// And the keys are nevertheless real members of the enumeration, which is
	// what the handoff pastes into the allowlist.
	for _, key := range samplingKeys {
		if !IsAuditMetadataKey(key) {
			t.Errorf("%q is not in the enumeration, so the handoff would drop it", key)
		}
	}
}

// TestAuditMetaKeys_TimerKeysRideOnlyTheTimerSeams pins the other direction: the
// two keys this package CAN honestly supply are carried by exactly the seams
// that arm or fire a timer, and by no other.
func TestAuditMetaKeys_TimerKeysRideOnlyTheTimerSeams(t *testing.T) {
	// Every seam that declares a deadline key must declare an ENUMERATED one,
	// or its record would carry a key the sink refuses.
	for seam, spec := range auditSeamSpecs {
		if spec.deadlineKey == "" {
			if spec.deadlineAt != nil {
				t.Errorf("seam %s derives a deadline but names no key", seam)
			}
			continue
		}
		if !IsAuditAtKey(spec.deadlineKey) {
			t.Errorf("seam %s names %q, which is not in the enumerated *-at set", seam, spec.deadlineKey)
		}
		if spec.deadlineAt == nil {
			t.Errorf("seam %s names a deadline key but derives no value", seam)
		}
		// A seam that derives a deadline must also be a SYSTEM-actor seam or a
		// seam that arms the timer: a deadline on a user action would be a
		// deadline nobody set.
		if spec.actor != AuditActorSystem && spec.deadlineKey != AuditKeyPaidHoldExpiresAt {
			t.Errorf("seam %s carries a deadline with actor %q; only the payment seam arms one on a user edge", seam, spec.actor)
		}
	}
	// The exact membership, asserted rather than described.
	if got := auditSeamSpecs[SeamTimerAExpiry].deadlineKey; got != AuditKeyUnpaidHoldExpiresAt {
		t.Errorf("timer-a carries %q, want %q", got, AuditKeyUnpaidHoldExpiresAt)
	}
	if got := auditSeamSpecs[SeamTimerBExpiry].deadlineKey; got != AuditKeyPaidHoldExpiresAt {
		t.Errorf("timer-b carries %q, want %q", got, AuditKeyPaidHoldExpiresAt)
	}
	if got := auditSeamSpecs[SeamPaymentSignalHeld].deadlineKey; got != AuditKeyPaidHoldExpiresAt {
		t.Errorf("the payment seam carries %q, want %q", got, AuditKeyPaidHoldExpiresAt)
	}
	for _, seam := range []AuditSeam{SeamProviderConfirmed, SeamProviderRejected, SeamConsumerCancel} {
		if got := auditSeamSpecs[seam].deadlineKey; got != "" {
			t.Errorf("seam %s carries %q; it ENDS the hold, so no deadline is in force", seam, got)
		}
	}
	// Both timer keys are the seam table's complete set: a third `*-at` key
	// would mean a new family member nobody justified.
	used := map[string]bool{}
	for _, spec := range auditSeamSpecs {
		if spec.deadlineKey != "" {
			used[spec.deadlineKey] = true
		}
	}
	for key := range used {
		if !IsAuditAtKey(key) {
			t.Errorf("a seam carries the unenumerated key %q", key)
		}
	}
	if len(used) != 2 {
		t.Errorf("the seams use %d deadline keys (%v), want the two timer deadlines", len(used), used)
	}
}

// TestAuditMetaKeys_HandoffListIsComplete is the mechanical form of the handoff
// TKT-150's owner receives: the exact set that goes into `allowedAtKeys`, the
// exact set that goes into `allowedCountKeys`, and the assertion that neither
// set is an open category.
//
// It is written as a test rather than as a comment so the handoff cannot drift
// from the code: if a key is added here, the count changes and the owner's edit
// is visibly incomplete until it is re-applied.
func TestAuditMetaKeys_HandoffListIsComplete(t *testing.T) {
	wantAt := []string{
		AuditKeyPaidHoldExpiresAt,
		AuditKeySampleWindowEndAt,
		AuditKeySampleWindowStartAt,
		AuditKeySampledAt,
		AuditKeyUnpaidHoldExpiresAt,
	}
	wantCount := []string{
		AuditKeyAggregatedEventCount,
		AuditKeySampleEveryCount,
	}
	if got := AuditAtKeys(); !equalStrings(got, wantAt) {
		t.Errorf("the *-at handoff list = %v, want %v", got, wantAt)
	}
	if got := AuditCountKeys(); !equalStrings(got, wantCount) {
		t.Errorf("the *-count handoff list = %v, want %v", got, wantCount)
	}
	// Five timestamps and two counts, and the assertion is on the NUMBERS as
	// well as the names: a silent addition to either list is exactly the drift
	// this pins.
	if len(wantAt) != 5 || len(wantCount) != 2 {
		t.Errorf("the handoff carries %d *-at and %d *-count keys; the recorded lists are 5 and 2",
			len(wantAt), len(wantCount))
	}
	// And the base four are NOT part of the handoff: internal/audit already
	// allowlists them (audit/emitter.go allowedTransitionMetaKeys), so pasting
	// them again would be a no-op that hides a real edit.
	for _, key := range []string{AuditKeyTid, AuditKeyFromState, AuditKeyToState, AuditKeyTrigger} {
		if IsAuditAtKey(key) || IsAuditCountKey(key) {
			t.Errorf("%q is in an enumerated family but is already in the base allowlist", key)
		}
	}
}

// equalStrings compares two string slices element-wise.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
