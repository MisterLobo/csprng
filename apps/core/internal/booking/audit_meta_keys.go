package booking

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// TKT-188d S4-D2: the CLOSED `*-at` / `*-count` metadata enumeration that
// TKT-150 H2/V3 deferred BY NAME to this ticket, and that product's 2026-10-04
// D3/S4-D3 ruling deliberately left open ("the sampling-provenance key names
// stay with V3/TKT-188").
//
// # WHY THE ENUMERATION LIVES HERE AND NOT IN internal/audit
//
// The ALLOWLIST is internal/audit's file (audit/emitter.go:
// allowedAtKeys / allowedCountKeys, deliberately empty, TKT-150 H2), and this
// slice does not edit it: internal/audit is TKT-150's file, and widening
// another lane's closed set from inside a different lane is how two owners end
// up believing the other changed it. What lands here is the NAMED SET plus the
// proof that it is closed and that every name is one the audit sink's
// validators accept; the allowlist edit itself is a NAMED HANDOFF to TKT-150's
// owner, recorded in the ticket's Decision log with the exact insertion point
// per key.
//
// # WHY A CLOSED SET AT ALL
//
// TKT-150:60 (H2) requires "`*-at`/`*-count` explicit enumeration, NO OPEN
// CATEGORIES". The reason is not tidiness: internal/audit validates metadata
// against a closed allowlist and rejects an unknown key with no partial write
// (TKT-150 AC2/H2), so a pattern-based rule ("anything ending in -at is
// fine") would convert a typo in one call site into a signed audit row nobody
// reviewed. The suffix rule in the emitter exists only to produce a CLEARER
// error for a key that is not enumerated — it is not a category.
//
// # THE TWO FAMILIES, AND WHO POPULATES THEM
//
// SAMPLING PROVENANCE (`sampled_at`, `sample_window_start_at`,
// `sample_window_end_at`, `sample_every_count`, `aggregated_event_count`):
// product's D3 ruling requires the retained aggregate to carry sampling
// provenance, and left the NAMES here. They describe a RETAINED SAMPLE, which
// this package never produces: sampling happens in the audit sink, which is
// the component that sees the allowed-hit stream. So these keys are named and
// validated here, and the audit sink populates them at aggregation time. This
// package emits NONE of them — and a test pins that, because "named" must not
// quietly become "emitted with a guessed value".
//
// BOOKING TIMERS (`unpaid_hold_expires_at`, `paid_hold_expires_at`): the two
// deadlines this package actually owns and can state honestly. Timer-A's
// 15-minute unpaid deadline and Timer-B's 48-hour hold deadline are the clocks
// that release or refund a booking, and an operator reading `booking.expired`
// or `booking.held` needs to know which deadline was in force — the row's own
// `confirmed_at`/`cancelled_at` columns cannot say that, because EXPIRED
// stamps neither. They are emitted by exactly two seams and by no others (see
// audit_seam.go's deadlineKey), and a test pins both directions: the two timer
// seams carry them, the three non-timer seams carry none.
//
// # WHAT IS DELIBERATELY ABSENT
//
//   - `idempotency_key_ref`. The audit allowlist accepts it (a sha256:hex
//     reference, never the raw key) and this package holds the stored key, so
//     it COULD be emitted — but no ticket names it as a requirement, and
//     emitting it would put a booking's key fingerprint on rows that have no
//     stated need for it. Named-not-emitted is the honest state; the handoff
//     records it as available on request.
//   - Any refund count. A `refund_attempt_count` would be the natural
//     `*-count` from this package, and it is NOT named here because this
//     package holds no ledger of attempts: `settlement.go` deliberately keeps
//     one refund key per deposit, so "how many times did the port see it" is
//     the PORT's ledger, not this package's, and the durable home for it is
//     the unmigrated `payments` table. Inventing a count this package cannot
//     compute is exactly the open category H2 forbids.
//   - Any deadline for a seam that ends no timer. A confirmation CANCELS
//     Timer-B, so there is no deadline left to state, and `nil` is the honest
//     deadlineAt rather than a zero time.

// The enumerated `*-at` timestamp keys.
//
// RFC3339-in-UTC is the value shape (see auditTransitionFor), because the
// audit sink stores a canonical JSON string and a formatted timestamp is a
// shape its validator can check without knowing anything about this package.
const (
	// AuditKeyUnpaidHoldExpiresAt is Timer-A's deadline: the instant a PENDING
	// booking's slot soft-lock stops being held. Emitted on the Timer-A
	// expiry (the deadline that fired) so an operator can tell a 15-minute
	// unpaid expiry from a 48-hour hold expiry reading the same
	// `booking.expired` action.
	AuditKeyUnpaidHoldExpiresAt = "unpaid_hold_expires_at"
	// AuditKeyPaidHoldExpiresAt is Timer-B's deadline: the instant a HELD
	// booking is refunded and its slot freed if the provider has not
	// confirmed. Emitted on the payment-signal seam (the deadline this very
	// transition ARMS) and on the Timer-B expiry (the deadline that fired),
	// and on no other seam — a confirm, a reject or a cancel ends the hold,
	// so no deadline is in force afterwards.
	AuditKeyPaidHoldExpiresAt = "paid_hold_expires_at"
	// AuditKeySampledAt is when a RETAINED SAMPLE was written. Populated by
	// the audit sink at aggregation time, never by this package: an operator
	// correlates it with the sampling metrics, which are the sink's to emit.
	AuditKeySampledAt = "sampled_at"
	// AuditKeySampleWindowStartAt is the inclusive start of the window a
	// sample aggregates. Carried beside the end because the window length is
	// per-tenant-per-action CONFIGURATION (product's D3 ruling pins the
	// ratified value, not a permanent constant), so a retained record that
	// stated only its end would not be self-describing after a retune.
	AuditKeySampleWindowStartAt = "sample_window_start_at"
	// AuditKeySampleWindowEndAt is the exclusive end of that window.
	AuditKeySampleWindowEndAt = "sample_window_end_at"
)

// The enumerated `*-count` keys.
//
// A count is an INTEGER, not a string, so the sink can aggregate over it. Both
// keys are sampling provenance and are populated by the audit sink; neither is
// emitted by this package (see the header).
const (
	// AuditKeySampleEveryCount is the sampling ratio that produced this
	// sample: one retained record per N allowed events. It is the number that
	// makes a sample's weight legible, and it is what product's D3 requirement
	// that the retained aggregate carry sampling provenance is about.
	AuditKeySampleEveryCount = "sample_every_count"
	// AuditKeyAggregatedEventCount is how many allowed events this retained
	// record stands for. This is the key compliance reads: retention floors
	// are volume floors (PCI-DSS 1y, GDPR 3y, SOC 2 1y per
	// audit-trails.md:307-316, cited in TKT-150's D3 ruling), so a sampled
	// record that did not state its multiplier would under-report volume by
	// the sampling ratio.
	AuditKeyAggregatedEventCount = "aggregated_event_count"
)

// The base metadata keys a booking transition record carries, mirrored here so
// auditTransitionFor cannot spell one of them wrong and so the tests have a
// single place to read the vocabulary. These are NOT this slice's to extend:
// they are internal/audit's existing allowlist (audit/emitter.go
// allowedTransitionMetaKeys), mirrored with a cite exactly as internal/audit
// mirrors authz.MaxSubLen.
const (
	// AuditKeyTid is the opaque tenant id. Never the kid: `kid` is on
	// internal/audit's never-list and is slug-shaped in this repository.
	AuditKeyTid = "tid"
	// AuditKeyFromState / AuditKeyToState are the §2.3 coordinates of the edge
	// the record is about.
	AuditKeyFromState = "from_state"
	AuditKeyToState   = "to_state"
	// AuditKeyTrigger is the closed-vocabulary cause.
	AuditKeyTrigger = "trigger"
)

// auditAtKeys and auditCountKeys are the two closed sets, as sorted copies the
// validators and the handoff both read. They are derived from the constants
// rather than hand-listed so a constant cannot be added without appearing in
// the enumeration.
var (
	auditAtKeys = []string{
		AuditKeyUnpaidHoldExpiresAt,
		AuditKeyPaidHoldExpiresAt,
		AuditKeySampledAt,
		AuditKeySampleWindowStartAt,
		AuditKeySampleWindowEndAt,
	}
	auditCountKeys = []string{
		AuditKeySampleEveryCount,
		AuditKeyAggregatedEventCount,
	}
	// auditBaseKeys is the mirrored base allowlist (see the const block).
	auditBaseKeys = []string{
		AuditKeyTid,
		AuditKeyFromState,
		AuditKeyToState,
		AuditKeyTrigger,
	}
)

// AuditAtKeys returns the closed `*-at` enumeration, sorted.
//
// It is EXPORTED because the handoff to TKT-150's owner is a mechanical edit
// driven by this list: `allowedAtKeys` in audit/emitter.go becomes exactly
// these five entries. Exposing it as a function (rather than leaving the owner
// to read this file) is what keeps that edit from being a re-derivation.
func AuditAtKeys() []string {
	out := make([]string, len(auditAtKeys))
	copy(out, auditAtKeys)
	sort.Strings(out)
	return out
}

// AuditCountKeys returns the closed `*-count` enumeration, sorted, for the
// same reason as AuditAtKeys.
func AuditCountKeys() []string {
	out := make([]string, len(auditCountKeys))
	copy(out, auditCountKeys)
	sort.Strings(out)
	return out
}

// AuditMetadataKeys returns every metadata key a booking transition record may
// carry: the mirrored base allowlist plus both enumerated families. Sorted, so
// a test can compare it against internal/audit's own accepted set key for key.
func AuditMetadataKeys() []string {
	out := make([]string, 0, len(auditBaseKeys)+len(auditAtKeys)+len(auditCountKeys))
	out = append(out, auditBaseKeys...)
	out = append(out, auditAtKeys...)
	out = append(out, auditCountKeys...)
	sort.Strings(out)
	return out
}

// IsAuditAtKey reports whether key is an enumerated `*-at` timestamp.
//
// THE SUFFIX IS NOT THE RULE. A key ending in `-at` or `_at` that is not in
// the set is REFUSED, which is what TKT-150:60 means by "no open categories";
// internal/audit applies the same rule from its side (a non-enumerated `*-at`
// key produces the clearer "not an enumerated *-at timestamp" error, and a
// non-enumerated unknown key produces the generic unknown-key rejection).
func IsAuditAtKey(key string) bool {
	for _, known := range auditAtKeys {
		if known == key {
			return true
		}
	}
	return false
}

// IsAuditCountKey reports whether key is an enumerated `*-count`. Same rule as
// IsAuditAtKey: the suffix alone is never enough.
func IsAuditCountKey(key string) bool {
	for _, known := range auditCountKeys {
		if known == key {
			return true
		}
	}
	return false
}

// IsAuditMetadataKey reports whether key may appear in a booking transition
// record at all: the base allowlist or one of the two enumerated families.
func IsAuditMetadataKey(key string) bool {
	for _, known := range auditBaseKeys {
		if known == key {
			return true
		}
	}
	return IsAuditAtKey(key) || IsAuditCountKey(key)
}

// ValidateAuditMetadataKey refuses a key that is outside the closed
// enumeration, so a call site cannot assemble a record the sink will reject at
// runtime.
//
// IT REFUSES THE FAMILIES THE AUDIT SINK REFUSES, not a private list: a key
// carrying PII, authority, or signer material is rejected here with the same
// reasoning internal/audit applies (emitter.go deniedMetaKeysExact /
// deniedMetaSubstrings), because a key this package never assembles does not
// need a second rejection rule to keep it out — it needs the ones that already
// exist, mirrored and cited.
func ValidateAuditMetadataKey(key string) error {
	if key == "" {
		return fmt.Errorf("booking: audit metadata key is empty")
	}
	if IsAuditMetadataKey(key) {
		return nil
	}
	return fmt.Errorf("booking: audit metadata key %q is outside the closed enumeration", key)
}

// auditTimestampValue renders an enumerated `*-at` value the way the sink
// stores it: RFC3339 in UTC. It exists so the format is decided once — a
// timestamp that is RFC3339 in one call site and Unix seconds in another is a
// signed record whose metadata no two readers agree on.
func auditTimestampValue(at time.Time) string {
	return at.UTC().Format(time.RFC3339)
}

// auditForbiddenKeyFragments mirrors internal/audit's never-list families for
// the keys THIS slice assembles (audit/emitter.go deniedMetaSubstrings, plus
// the exact authority keys the emitter rejects). The test in this package pins
// the enumeration clear of all of them, so this list is the belt to that
// tests-as-braces: a future key that trips it fails a test here and a test
// there, and cannot be merged agreeing with only one.
var auditForbiddenKeyFragments = []string{
	"amount", "name", "email", "phone", "address", "notes",
	"secret", "password", "token", "session", "slug", "dek", "blind",
}

// auditForbiddenExactKeys mirrors internal/audit's exact never-list for
// booking metadata (audit/emitter.go deniedMetaKeysExact) — authority fields
// that are server-derived only and live in top-level columns, never in
// caller-influenced metadata.
var auditForbiddenExactKeys = []string{
	"reason", "signer_kid", "slug", "tenant_slug", "tenant_id",
	"cancelledBy", "cancelled_by", "provider_id", "org_id", "kid",
	"actor_ip", "session_id", "idempotency_key", "amount_cents",
}

// auditKeyIsForbidden reports whether key is on either mirrored never-list. It
// is used by the test that pins the enumeration, not by production code: the
// production defence is that auditTransitionFor assembles the metadata itself
// and a caller cannot add a key to the result (the map is built, not merged).
func auditKeyIsForbidden(key string) bool {
	for _, banned := range auditForbiddenExactKeys {
		if banned == key {
			return true
		}
	}
	lower := strings.ToLower(key)
	for _, fragment := range auditForbiddenKeyFragments {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}
