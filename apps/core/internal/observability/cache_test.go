package observability

import (
	"strings"
	"testing"
)

func TestCacheKeyIncludesAllThreeComponents(t *testing.T) {
	key, err := CacheKey("t_9f3k", "envelopehash", "v3")
	if err != nil {
		t.Fatalf("CacheKey: %v", err)
	}
	for _, want := range []string{"t_9f3k", "envelopehash", "v3"} {
		if !strings.Contains(key, want) {
			t.Errorf("cache key %q does not include %q", key, want)
		}
	}
}

func TestCacheKeyIsolatesTenants(t *testing.T) {
	a, err := CacheKey("t_a", "samehash", "v3")
	if err != nil {
		t.Fatalf("CacheKey: %v", err)
	}
	b, err := CacheKey("t_b", "samehash", "v3")
	if err != nil {
		t.Fatalf("CacheKey: %v", err)
	}
	if a == b {
		t.Fatalf("cache keys across tenants collided: %q", a)
	}
}

func TestCacheKeyRejectsEmptyComponents(t *testing.T) {
	for _, tc := range []struct{ tenant, hash, rubric string }{
		{"", "h", "v"},
		{"t", "", "v"},
		{"t", "h", ""},
	} {
		if _, err := CacheKey(tc.tenant, tc.hash, tc.rubric); err == nil {
			t.Errorf("expected error for empty component in %+v", tc)
		}
	}
}
