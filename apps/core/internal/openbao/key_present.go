// KeyPresent reports whether the Transit key `key` exists in the mount
// at `slug`. It is a READ-ONLY presence probe — it never creates,
// rotates, or destroys anything — and it is the byte-checked presence
// read the `admin transit-backfill` sweep (TKT-316s;
// internal/backfill/market_transit.go) uses to decide between the
// provisioned and backfilled verdict classes without writing.
//
// Fail-closed contract: the mount slug must be a pinned-grammar mount
// slug (the same grammar MarketTransitUnwrapper binds at construction —
// lower-kebab path segments, one or more, slash-joined); anything
// outside it is refused before any dial. The key must be a single
// lower-kebab segment — every real caller passes PerPurposeKeyName
// output (`<slug>-market`), and a slash in the key position would
// address a different Transit path than the caller bound. A Transit
// read error is returned as-is (wrapped with the mount and key, never
// with any key material); the caller classifies it. A nil/empty
// response is NOT an error — it reports (false, nil), mirroring
// ReadTRK's absence convention.
package openbao

import (
	"fmt"
	"regexp"
)

// transitKeySegmentPattern pins the key grammar for KeyPresent: exactly
// one lower-kebab segment, at most 64 bytes, no slashes. The mount is
// deliberately NOT pinned to this grammar — mounts admit slash-joined
// segments per marketMountSlugPattern (the corpus-precedent mounts such
// as "tenant/<slug>") — but a Transit key probed for purpose-key
// presence is always a flat single segment: every real caller passes
// PerPurposeKeyName(<slug>, PurposeMarket) → "<slug>-market", where
// <slug> already passed ValidateTenantID. A slash in the key position
// would address a path the caller never bound, so it is refused before
// any dial.
var transitKeySegmentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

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
	if !transitKeySegmentPattern.MatchString(k) {
		return false, fmt.Errorf("openbao: transit key presence probe key %q is outside the pinned single-segment grammar", key)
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
