// Slug validation for the tenant journey (TKT-049 Slice A).
//
// Frozen rule (TKT-049 Step 1 contract freeze, 2026-09-12): 1–63 chars,
// start with a lowercase letter:
//
//	^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$
//
// This TIGHTENS the legacy provision-slug rule (1–64, may start with a
// digit). The 63-char cap is the DNS label limit (RFC 1035); the old 64
// is a bug, not a competing spec. provisioner.go is deliberately left
// untouched (out of slice scope); enforcement lives here plus the
// 000006 migration's tenants_slug_format_chk tightening.
package journey

import (
	"fmt"
	"regexp"
)

// slugPattern is the compiled frozen slug shape. The alternation is
// grouped so the ^…$ anchors apply to both branches (the draft's
// SlugPattern constant is the documentation form; this is the
// enforcement form — same language).
var slugPattern = regexp.MustCompile(`^(?:[a-z][a-z0-9-]{0,61}[a-z0-9]|[a-z])$`)

// ValidateSlug reports whether slug satisfies the frozen rule. It
// returns nil when valid, otherwise a *JourneyError with code
// "invalid_slug" (HTTP 400).
func ValidateSlug(slug string) error {
	if slug == "" {
		return &JourneyError{Code: CodeInvalidSlug, Message: "slug cannot be empty", HTTPStatus: 400}
	}
	if len(slug) > MaxSlugLength {
		return &JourneyError{
			Code:       CodeInvalidSlug,
			Message:    fmt.Sprintf("slug must be 1–%d characters", MaxSlugLength),
			HTTPStatus: 400,
		}
	}
	if !slugPattern.MatchString(slug) {
		return &JourneyError{
			Code:       CodeInvalidSlug,
			Message:    "slug must start with a lowercase letter, end alphanumeric, interior lowercase alphanumeric or hyphen",
			HTTPStatus: 400,
		}
	}
	return nil
}
