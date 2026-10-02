package cache

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/csprng/core/internal/availability"
)

// slugRegex mirrors provision.slugRegex (provisioner.go:65):
// lowercase alnum + hyphens, 1–64 chars, no leading/trailing
// hyphen. Duplicated — not shared — for the same reason the probe
// duplicates valkeyPassword/loadValkeyCACert: the provision helpers
// are unexported and exporting them would widen the provision API
// for a cache call site. The copies are linked by this comment and
// must stay in step.
var slugRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$`)

// hashRegex admits only lowercase hex digests: the identity hash is
// fixed-shape by construction, so anything else in that position is
// separator smuggling (`:`, `*`, whitespace) and is rejected rather
// than escaped.
var hashRegex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// validateSlug rejects empty/malformed slugs before any key is
// built or any wire is touched (validation-before-wire: an invalid
// slug surfaces as a validation error, never as a connect/query
// failure — provision steps_test.go precedent).
func validateSlug(slug string) error {
	if !slugRegex.MatchString(slug) {
		return &Error{Op: "KEY", Kind: KindUnknown, err: fmt.Errorf("invalid slug %q: must match [a-z0-9-], 1-64 chars", slug)}
	}
	return nil
}

// prefix returns the mandatory tenant key prefix for slug.
func prefix(slug string) string { return "{" + slug + "}:" }

// checkPrefixed enforces the {slug}: key discipline: every key the
// client emits MUST carry the construction-time slug prefix.
// Unprefixed (or foreign-prefix) keys are rejected, never formatted
// — the client does not guess scope (ADR-011 offboard wipes
// {slug}:*; an unscoped write would escape the wipe boundary).
func checkPrefixed(slug, key string) error {
	p := prefix(slug)
	if !strings.HasPrefix(key, p) || len(key) == len(p) {
		return &Error{Op: "KEY", Kind: KindUnknown, err: fmt.Errorf("key %q missing required prefix %q", key, p)}
	}
	return nil
}

// RateLimitKey builds the rate-limit counter key for slug:
// {slug}:ratelimit:api:consumer:{identityHash} (ADR-023 key family
// `{slug}:ratelimit:api:consumer:{consumer_id}` with the consumer
// identifier hashed per the PII rule (b) — bare enumerable
// identifiers in key names are denied by default).
//
// idHash must be the output of availability.IdentityHash (64 hex
// chars); anything else is rejected so separators cannot be
// smuggled into key names. No PII crosses this function in either
// direction: raw kid/sub stay with the caller, only the digest
// enters the key.
func RateLimitKey(slug, idHash string) (string, error) {
	if err := validateSlug(slug); err != nil {
		return "", err
	}
	if !hashRegex.MatchString(idHash) {
		return "", &Error{Op: "KEY", Kind: KindUnknown, err: fmt.Errorf("identity hash must be 64 hex chars")}
	}
	return prefix(slug) + "ratelimit:api:consumer:" + idHash, nil
}

// RateLimitKeyForTarget builds the dimensioned rate-limit key per
// ADR-028 D3:
//
//	rate_limit_key = "{slug}:ratelimit:api:consumer:" caller_hash [ ":provider:" provider_token ] [ ":w:" window_token ]
//
// The caller-tier sustained bucket (empty target, empty window
// name) delegates to RateLimitKey, so it is byte-identical to the
// pre-amendment key by construction — additions are rollout-free
// (ADR-028 D7). The :w: segment is last so a family prefix scan
// groups tiers before targets before windows.
//
// Validation runs before any key is built or any wire is touched:
// a :-bearing target or window name is separator smuggling and is
// rejected, never escaped (mirrors hashRegex discipline above).
// Raw kid/sub never reach this function — only the digest does.
func RateLimitKeyForTarget(slug, idHash, target, windowName string) (string, error) {
	if target == "" && windowName == "" {
		return RateLimitKey(slug, idHash)
	}
	if err := validateSlug(slug); err != nil {
		return "", err
	}
	if !hashRegex.MatchString(idHash) {
		return "", &Error{Op: "KEY", Kind: KindUnknown, err: fmt.Errorf("identity hash must be 64 hex chars")}
	}
	if err := availability.ValidateCounterTarget(target); err != nil {
		return "", &Error{Op: "KEY", Kind: KindUnknown, err: err}
	}
	if err := availability.ValidateWindowName(windowName); err != nil {
		return "", &Error{Op: "KEY", Kind: KindUnknown, err: err}
	}
	key := prefix(slug) + "ratelimit:api:consumer:" + idHash
	if target != "" {
		key += ":provider:" + target
	}
	if windowName != "" {
		key += ":w:" + windowName
	}
	return key, nil
}
