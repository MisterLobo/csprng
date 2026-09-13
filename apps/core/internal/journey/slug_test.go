package journey

import (
	"strings"
	"testing"
)

func TestValidateSlugFrozenRule(t *testing.T) {
	valid := []string{
		"a",
		"z",
		"ab",
		"acme",
		"acme-123",
		"a-b-c",
		strings.Repeat("a", 63),
		"a" + strings.Repeat("b", 61) + "c", // exactly 63: 1 + 61 + 1
	}
	for _, slug := range valid {
		if err := ValidateSlug(slug); err != nil {
			t.Errorf("ValidateSlug(%q) = %v, want nil", slug, err)
		}
	}

	invalid := []string{
		"",
		"A",
		"Acme",
		"1abc", // leading digit (the old drift — now rejected)
		"9lives",
		"-abc",
		"abc-",
		"ab_c",
		"ab c",
		strings.Repeat("a", 64), // old 64-char cap — now rejected
		strings.Repeat("a", 100),
		"a" + strings.Repeat("b", 62) + "c", // 64 chars
	}
	for _, slug := range invalid {
		err := ValidateSlug(slug)
		if err == nil {
			t.Errorf("ValidateSlug(%q) = nil, want invalid_slug", slug)
			continue
		}
		je := AsJourneyError(err)
		if je == nil || je.Code != CodeInvalidSlug || je.HTTPStatus != 400 {
			t.Errorf("ValidateSlug(%q) = %v, want code=%q status=400", slug, err, CodeInvalidSlug)
		}
	}
}
