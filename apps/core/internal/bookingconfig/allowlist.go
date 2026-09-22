package bookingconfig

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Object names accepted by ValidateBody (the five writable config
// objects from TKT-145 §3). org_settings KV overflow is "org_settings".
const (
	ObjectBlocks           = "availability_blocks"
	ObjectOverrides        = "availability_overrides"
	ObjectProviderSettings = "provider_settings"
	ObjectOrgPolicies      = "org_booking_policies"
	ObjectOrgKV            = "org_settings"
)

// Per-object writable key sets (TKT-145 §3, EXACT vocabulary).
var (
	writableBlocks = map[string]struct{}{
		"day_of_week": {}, "start_local": {}, "end_local": {},
		"timezone": {}, "buffer_minutes": {}, "is_active": {},
	}
	writableOverrides = map[string]struct{}{
		"start_date": {}, "end_date": {}, "start_local": {},
		"end_local": {}, "timezone": {}, "is_blocking": {}, "reason": {},
	}
	writableProviderSettings = map[string]struct{}{
		"slot_duration_minutes": {}, "booking_pending_timeout_minutes": {},
		"confirmation_timeout_hours": {}, "timezone": {},
		"service_slot_durations": {},
	}
	writableOrgPolicies = map[string]struct{}{
		"consumer_cancel_refund_48h": {}, "consumer_cancel_refund_24h": {},
		"consumer_cancel_no_refund_under_24h": {}, "no_show_grace_minutes": {},
		"min_booking_notice_minutes": {}, "max_advance_book_days": {},
		"industry": {}, "reminder_tiers": {},
	}
)

// typedVocabulary is the union of the typed S1–S3/S6 columns. Any
// org_settings KV key in this set shadows a typed column and is rejected
// (TKT-142 R6 forbidden-duplicate rule, TKT-145 §3). Built once from the
// writable sets above so the rule cannot drift from the vocabulary.
var typedVocabulary = func() map[string]struct{} {
	out := map[string]struct{}{}
	for _, set := range []map[string]struct{}{writableProviderSettings, writableOrgPolicies} {
		for k := range set {
			out[k] = struct{}{}
		}
	}
	return out
}()

// WritableKeys returns the per-object writable key set. ok=false for
// unknown object names (callers treat as deny — never default-allow).
func WritableKeys(object string) (keys map[string]struct{}, ok bool) {
	switch object {
	case ObjectBlocks:
		return writableBlocks, true
	case ObjectOverrides:
		return writableOverrides, true
	case ObjectProviderSettings:
		return writableProviderSettings, true
	case ObjectOrgPolicies:
		return writableOrgPolicies, true
	}
	return nil, false
}

// never-writable matchers (TKT-145 §3 "Never-writable anywhere" list).
// Each has a TKT-152 negative case. Matched body keys are treated as
// unknown keys (422 + denial audit), never silently dropped.
var (
	neverWritableExact = map[string]struct{}{
		"id": {}, "provider_id": {}, "org_id": {},
		"kid": {}, "tenant_id": {}, "tenant_scope": {}, "schema": {},
		"created_at": {}, "updated_at": {},
		"role": {}, "roles": {}, "is_admin": {}, "permissions": {},
		"bookable": {}, "status": {},
	}
	// Prefix matches (stripe_*/payment_*/approval* + credential families).
	neverWritablePrefix = []string{
		"stripe_", "payment_", "password", "secret", "token", "approval",
	}
)

// isNeverWritable reports whether key is on the privileged-key injection
// list. org_id is phantom on blocks/overrides (no column per TKT-142
// (b)); provider_id/org_id are server-derived everywhere (A3 rule).
func isNeverWritable(key string) bool {
	if _, ok := neverWritableExact[key]; ok {
		return true
	}
	for _, p := range neverWritablePrefix {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// ValidateBody enforces the TKT-145 §3 mass-assignment allowlist on a
// decoded write body BEFORE storage is touched:
//
//   - Any body key outside the per-object writable list → 422 + denial
//     audit (reason "unknown-key"); readonly/server-derived/phantom keys
//     (id, provider_id, body org_id, created_at, kid/tenant, role claims,
//     stripe_*/payment_*, approval*/bookable/status, password*/secret*/
//     token*) are treated as unknown keys with reason "privileged-key"
//     (422 + denial audit), NEVER silently dropped.
//   - org_settings KV: shadowing a typed-vocabulary key → 422
//     "kv-shadow" (forbidden-duplicate rule); values must re-marshal to
//     JSON ("kv-value").
//   - overrides.reason: string|null; overlong → 422 "reason-too-long";
//     invalid UTF-8 → 422 "reason-invalid" (SanitizeReason inside
//     ReasonPtr distinguishes; length vs encoding get distinct codes).
//   - provider_settings.service_slot_durations: object {"default": int,
//     "<serviceKey>": int}, keys `default` + alphanumerics/-/_ ≤64 chars,
//     values positive ints 5–480; shape violations → 422
//     "durations-shape" (VALUE ranges jointly owned with TKT-103, shape
//     enforced here).
//   - Unknown object names → 422 "unknown-object" (deny-by-default).
//
// The write is rejected ATOMICALLY: this function is pure (no storage
// I/O), so a non-allow Decision means the caller must not apply ANY key
// (NT-M1 re-reads the row to prove no partial apply).
func ValidateBody(object string, body map[string]any, c Caller, resourceID string) Decision {
	deny422 := func(reason string) Decision {
		return Decision{
			Allow:  false,
			Status: 422,
			Reason: reason,
			Denial: &DenialEvent{
				Action:       "booking_config.write.denied",
				ActorID:      c.UserID,
				Role:         string(c.Role),
				ResourceType: object,
				ResourceID:   resourceID,
				Reason:       reason,
				Status:       422,
				Kid:          c.Kid,
			},
		}
	}
	if object == ObjectOrgKV {
		return validateKVBody(body, c, resourceID, deny422)
	}
	writable, ok := WritableKeys(object)
	if !ok {
		return deny422("unknown-object")
	}
	for key, val := range body {
		if _, ok := writable[key]; !ok {
			if isNeverWritable(key) {
				return deny422("privileged-key")
			}
			return deny422("unknown-key")
		}
		// Per-key value-shape checks on writable keys.
		if object == ObjectOverrides && key == "reason" {
			if d, bad := checkReasonValue(val, deny422); bad {
				return d
			}
		}
		if object == ObjectProviderSettings && key == "service_slot_durations" {
			if d, bad := checkDurationsValue(val, deny422); bad {
				return d
			}
		}
	}
	return Decision{Allow: true, Status: 200, Reason: "ok"}
}

// validateKVBody enforces the org_settings KV rules: any key NOT in the
// typed vocabulary is writable; shadowing keys → 422 "kv-shadow"; values
// must be valid JSON (re-marshalable) → else 422 "kv-value". Never-
// writable / unknown keys are still 422 (privileged-key/unknown-key):
// the KV object has no fixed writable list, but injection probes must
// not find a home there either.
func validateKVBody(body map[string]any, c Caller, resourceID string, deny422 func(string) Decision) Decision {
	for key, val := range body {
		if _, shadow := typedVocabulary[key]; shadow {
			return deny422("kv-shadow")
		}
		if isNeverWritable(key) {
			return deny422("privileged-key")
		}
		if _, err := json.Marshal(val); err != nil {
			return deny422("kv-value")
		}
	}
	return Decision{Allow: true, Status: 200, Reason: "ok"}
}

// checkReasonValue validates an overrides-body reason: null (absent) or
// string (sanitized + ≤500 scalars). Returns (Decision, true) on reject.
func checkReasonValue(val any, deny422 func(string) Decision) (Decision, bool) {
	if val == nil {
		return Decision{}, false
	}
	s, ok := val.(string)
	if !ok {
		return deny422("reason-invalid"), true
	}
	sanitized, err := SanitizeReason(s)
	if err != nil {
		return deny422("reason-invalid"), true
	}
	if err := CheckReasonLength(sanitized); err != nil {
		// NT-M5: 501-char reason → 422 + denial audit.
		return deny422("reason-too-long"), true
	}
	return Decision{}, false
}

// checkDurationsValue validates service_slot_durations shape: a JSON
// object whose keys are `default` or alphanumerics/-/_ ≤64 chars and
// whose values are positive ints 5–480. Decoded JSON numbers arrive as
// float64 (whole) or json.Number/int/float variants — all accepted when
// integral and in range; anything else → 422 "durations-shape" (NT-M7).
func checkDurationsValue(val any, deny422 func(string) Decision) (Decision, bool) {
	obj, ok := val.(map[string]any)
	if !ok {
		return deny422("durations-shape"), true
	}
	for k, v := range obj {
		if !validDurationKey(k) {
			return deny422("durations-shape"), true
		}
		n, ok := jsonNumberToInt(v)
		if !ok || n < 5 || n > 480 {
			return deny422("durations-shape"), true
		}
	}
	return Decision{}, false
}

// validDurationKey: "default" or [A-Za-z0-9-_]{1,64}.
func validDurationKey(k string) bool {
	if k == "default" {
		return true
	}
	if k == "" || len(k) > 64 {
		return false
	}
	for i := 0; i < len(k); i++ {
		ch := k[i]
		if ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' {
			continue
		}
		return false
	}
	return true
}

// jsonNumberToInt coerces decoded-JSON numbers to int when integral.
// Rejects NaN/Inf, fractions, and non-numbers (never-writable probes
// like nested objects arrive here as non-numbers → reject).
func jsonNumberToInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int8:
		return int(n), true
	case int16:
		return int(n), true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case float32:
		return floatToInt(float64(n))
	case float64:
		return floatToInt(n)
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return floatToInt(f)
	}
	return 0, false
}

func floatToInt(f float64) (int, bool) {
	if f != float64(int(f)) {
		return 0, false
	}
	// Guard absurd magnitudes before int conversion (overflow-safe:
	// durations are small; anything beyond rune-scale input is out of
	// range anyway — the 5–480 check happens at the caller).
	if f < -1e9 || f > 1e9 {
		return 0, false
	}
	return int(f), true
}

// TypedVocabularyKeys returns the sorted typed-vocabulary key list (the
// KV forbidden-duplicate set). Exposed for handlers that need to explain
// a kv-shadow rejection without duplicating the set.
func TypedVocabularyKeys() []string {
	out := make([]string, 0, len(typedVocabulary))
	for k := range typedVocabulary {
		out = append(out, k)
	}
	// Insertion order of a Go map is random; sort for determinism.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// runeCount is a tiny helper kept for symmetry with CheckReasonLength
// call sites that count scalars on raw (unsanitized) input for logging.
func runeCount(s string) int {
	return utf8.RuneCountInString(s)
}
