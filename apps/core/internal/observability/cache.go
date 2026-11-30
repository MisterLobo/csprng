package observability

import "strings"

// CacheKey builds the cross-stage search cache key from the pinned tuple
// `(tenant_id, envelope_hash, rubric_version)` — never a query-hash-only
// key. A key that omits the tenant allows cross-tenant bleed, and a key
// that names only a query hash leaks query content into the cache.
//
// All three components are mandatory: an absent component is rejected
// rather than defaulted, because a default would silently widen the key's
// scope. Components are joined with a separator that cannot occur inside
// them (the caller supplies opaque ids/hashes; the tenant id is the
// schema slug).
func CacheKey(tenantID, envelopeHash, rubricVersion string) (string, error) {
	if tenantID == "" || envelopeHash == "" || rubricVersion == "" {
		return "", ErrEmptyCacheKeyComponent
	}
	if strings.ContainsAny(tenantID, "\x00/") || strings.ContainsAny(envelopeHash, "\x00/") || strings.ContainsAny(rubricVersion, "\x00/") {
		return "", ErrEmptyCacheKeyComponent
	}
	return "search:" + tenantID + ":" + envelopeHash + ":" + rubricVersion, nil
}
