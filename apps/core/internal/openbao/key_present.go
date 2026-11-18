// KeyPresent reports whether the Transit key `key` exists in the mount
// at `slug`. It is a READ-ONLY presence probe — it never creates,
// rotates, or destroys anything — and it is the byte-checked presence
// read the `admin transit-backfill` sweep (TKT-316s;
// internal/backfill/market_transit.go) uses to decide between the
// provisioned and backfilled verdict classes without writing.
//
// Fail-closed contract: both arguments must be non-empty lower-kebab
// path segments per the pinned mount grammar (the same grammar
// MarketTransitUnwrapper binds at construction); anything outside it is
// refused before any dial. A Transit read error is returned as-is
// (wrapped with the mount and key, never with any key material); the
// caller classifies it. A nil/empty response is NOT an error — it
// reports (false, nil), mirroring ReadTRK's absence convention.
package openbao

import (
	"fmt"
)

// KeyPresent probes /v1/<slug>/keys/<key> for the key's existence.
// It never writes. key must be a single path segment; slug must be a
// pinned-grammar mount slug.
func (c *TransitClient) KeyPresent(slug, key string) (bool, error) {
	m := slug
	if m == "" {
		return false, fmt.Errorf("openbao: transit key presence probe requires a mount slug")
	}
	if !marketMountSlugPattern.MatchString(m) {
		return false, fmt.Errorf("openbao: transit key presence probe mount slug %q is outside the pinned grammar", slug)
	}
	k := key
	if k == "" {
		return false, fmt.Errorf("openbao: transit key presence probe requires a key name")
	}
	if !marketMountSlugPattern.MatchString(k) {
		return false, fmt.Errorf("openbao: transit key presence probe key %q is outside the pinned grammar", key)
	}
	secret, err := c.logical.Read(fmt.Sprintf("%s/keys/%s", m, k))
	if err != nil {
		return false, fmt.Errorf("read transit key %q at mount %q: %w", k, m, err)
	}
	if secret == nil || secret.Data == nil {
		return false, nil
	}
	return true, nil
}
