package authz

// TKT-088 direct unit tests for SubjectForTenant (the founder-sub
// resolver behind journey subject-continuation). Memory-path only:
// the DB branch mirrors lookup's DB-first precedence and is
// covered by review (no live DB in unit scope). Expiry-
// independence IS pinned here: bound memory records are purge-
// exempt, so a clock-advanced registry exercises exactly the
// "expired-but-present" shape the DB path serves live.

import (
	"testing"
	"time"
)

func TestSubjectForTenantMemory(t *testing.T) {
	t.Run("bound tenant resolves founder", func(t *testing.T) {
		r := NewBootstrapRegistry()
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		sub, ok := r.SubjectForTenant("tenant-1")
		if !ok || sub != "sub-a" {
			t.Fatalf("SubjectForTenant = %q/%v, want sub-a/true", sub, ok)
		}
	})

	t.Run("unknown tenant reports false", func(t *testing.T) {
		r := NewBootstrapRegistry()
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		if sub, ok := r.SubjectForTenant("tenant-9"); ok || sub != "" {
			t.Fatalf("SubjectForTenant(unknown) = %q/%v, want \"\"/false", sub, ok)
		}
	})

	t.Run("unbound tracked session is not a founder", func(t *testing.T) {
		r := NewBootstrapRegistry()
		r.Track("jti-a", "sub-a", r.clock()().Unix()+3600)
		if sub, ok := r.SubjectForTenant("tenant-1"); ok || sub != "" {
			t.Fatalf("SubjectForTenant(unbound) = %q/%v, want \"\"/false", sub, ok)
		}
	})

	t.Run("revoked binding reports false", func(t *testing.T) {
		r := NewBootstrapRegistry()
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		r.Revoke("jti-a")
		if sub, ok := r.SubjectForTenant("tenant-1"); ok || sub != "" {
			t.Fatalf("SubjectForTenant(revoked) = %q/%v, want \"\"/false", sub, ok)
		}
	})

	t.Run("revoked subject reports false", func(t *testing.T) {
		r := NewBootstrapRegistry()
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		r.RevokeSubject("sub-a")
		if sub, ok := r.SubjectForTenant("tenant-1"); ok || sub != "" {
			t.Fatalf("SubjectForTenant(revoked-sub) = %q/%v, want \"\"/false", sub, ok)
		}
	})

	t.Run("conflicting founders are ambiguous, deny", func(t *testing.T) {
		r := NewBootstrapRegistry()
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		if err := r.BindTenant("jti-b", "sub-b", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		if sub, ok := r.SubjectForTenant("tenant-1"); ok || sub != "" {
			t.Fatalf("SubjectForTenant(ambiguous) = %q/%v, want \"\"/false", sub, ok)
		}
	})

	t.Run("agreeing bindings resolve", func(t *testing.T) {
		r := NewBootstrapRegistry()
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		if err := r.BindTenant("jti-b", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		sub, ok := r.SubjectForTenant("tenant-1")
		if !ok || sub != "sub-a" {
			t.Fatalf("SubjectForTenant = %q/%v, want sub-a/true", sub, ok)
		}
	})

	t.Run("nil registry and empty tenant are safe", func(t *testing.T) {
		var nilReg *BootstrapRegistry
		if sub, ok := nilReg.SubjectForTenant("tenant-1"); ok || sub != "" {
			t.Fatalf("nil SubjectForTenant = %q/%v, want \"\"/false", sub, ok)
		}
		r := NewBootstrapRegistry()
		if sub, ok := r.SubjectForTenant(""); ok || sub != "" {
			t.Fatalf("empty-tenant SubjectForTenant = %q/%v, want \"\"/false", sub, ok)
		}
	})

	t.Run("expired binding still resolves founder (lifetime incident)", func(t *testing.T) {
		base := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
		cur := base
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return cur }
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		// Past the 30m horizon — the live shape (bound 08:37Z,
		// presented 09:24Z). The founder FACT does not expire.
		cur = base.Add(2 * time.Hour)
		sub, ok := r.SubjectForTenant("tenant-1")
		if !ok || sub != "sub-a" {
			t.Fatalf("SubjectForTenant(expired) = %q/%v, want sub-a/true", sub, ok)
		}
	})

	t.Run("revoked-then-expired binding still denies (revocation outlives expiry)", func(t *testing.T) {
		base := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
		cur := base
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return cur }
		if err := r.BindTenant("jti-a", "sub-a", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		cur = base.Add(2 * time.Hour)
		r.Revoke("jti-a")
		if sub, ok := r.SubjectForTenant("tenant-1"); ok || sub != "" {
			t.Fatalf("SubjectForTenant(revoked, expired) = %q/%v, want \"\"/false", sub, ok)
		}
	})
}
