package authz

// TKT-088 lifetime slice: the bootstrap session TTL is configurable
// (dev 1y via CSPRNG_BOOTSTRAP_SESSION_TTL) with the 30m constant
// as the prod default and fail-closed fallback. These tests pin
// that BOTH halves honor the configured horizon: the mint exp and
// the registry record lifetimes (bind bumps, revoke tombstones,
// purge horizon).

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMintRespectsConfiguredTTL(t *testing.T) {
	sub := uuid.New().String()

	t.Run("zero config TTL mints the 30m default", func(t *testing.T) {
		cfg := testBootstrapConfig()
		raw, _, err := MintBootstrapCredential(sub, cfg)
		if err != nil {
			t.Fatal(err)
		}
		sess, err := ValidateBootstrapCredential(raw, cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		if sess.Expiry-sess.IssuedAt != int64(BootstrapSessionTTL.Seconds()) {
			t.Fatalf("exp-iat = %d, want default %d", sess.Expiry-sess.IssuedAt, int64(BootstrapSessionTTL.Seconds()))
		}
	})

	t.Run("positive config TTL mints that window", func(t *testing.T) {
		cfg := testBootstrapConfig()
		cfg.TTL = 2 * time.Hour
		raw, _, err := MintBootstrapCredential(sub, cfg)
		if err != nil {
			t.Fatal(err)
		}
		sess, err := ValidateBootstrapCredential(raw, cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		if sess.Expiry-sess.IssuedAt != int64((2 * time.Hour).Seconds()) {
			t.Fatalf("exp-iat = %d, want 7200", sess.Expiry-sess.IssuedAt)
		}
	})
}

func TestRegistrySessionTTLResolver(t *testing.T) {
	var nilReg *BootstrapRegistry
	if nilReg.sessionTTL() != BootstrapSessionTTL {
		t.Fatal("nil registry must resolve the prod default")
	}
	if NewBootstrapRegistry().sessionTTL() != BootstrapSessionTTL {
		t.Fatal("unset field must resolve the prod default")
	}
	r := NewBootstrapRegistry()
	r.SessionTTL = -time.Minute
	if r.sessionTTL() != BootstrapSessionTTL {
		t.Fatal("negative field must fail closed to the prod default")
	}
	r.SessionTTL = 8760 * time.Hour
	if r.sessionTTL() != 8760*time.Hour {
		t.Fatal("positive field must win")
	}
}

func ttlTestClock() (base time.Time, now *time.Time) {
	base = time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	cur := base
	return base, &cur
}

func TestRegistryBindHonorsSessionTTL(t *testing.T) {
	t.Run("bind bumps to the configured horizon", func(t *testing.T) {
		base, cur := ttlTestClock()
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return *cur }
		r.SessionTTL = 2 * time.Hour
		if err := r.BindTenant("jti-1", "sub-1", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		if got := r.sessions["jti-1"].expiry; got != base.Add(2*time.Hour).Unix() {
			t.Fatalf("bind expiry = %d, want base+2h", got)
		}
	})

	t.Run("unset field binds to the 30m default", func(t *testing.T) {
		base, cur := ttlTestClock()
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return *cur }
		if err := r.BindTenant("jti-1", "sub-1", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		if got := r.sessions["jti-1"].expiry; got != base.Add(BootstrapSessionTTL).Unix() {
			t.Fatalf("bind expiry = %d, want base+30m", got)
		}
	})
}

func TestRegistryPurgeHonorsSessionTTL(t *testing.T) {
	t.Run("binding survives past 30m under a long horizon", func(t *testing.T) {
		base, cur := ttlTestClock()
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return *cur }
		r.SessionTTL = 2 * time.Hour
		if err := r.BindTenant("jti-1", "sub-1", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		*cur = base.Add(90 * time.Minute)
		if sub, ok := r.SubjectForTenant("tenant-1"); !ok || sub != "sub-1" {
			t.Fatal("binding purged at 90m under a 2h horizon (the 30m-only bug)")
		}
	})

	t.Run("bound founder record survives past the horizon (founder fact, not liveness)", func(t *testing.T) {
		base, cur := ttlTestClock()
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return *cur }
		r.SessionTTL = 2 * time.Hour
		if err := r.BindTenant("jti-1", "sub-1", "tenant-1"); err != nil {
			t.Fatal(err)
		}
		*cur = base.Add(3 * time.Hour)
		// TKT-088 lifetime incident REVERSAL: this subtest used to
		// assert purge-drop past the horizon. Bound records are
		// founder FACTS exempt from purge — expiry never revokes
		// foundership — so old rows stay continuable; only absent
		// records deny.
		if sub, ok := r.SubjectForTenant("tenant-1"); !ok || sub != "sub-1" {
			t.Fatal("bound founder record must survive past its nominal horizon")
		}
	})
}

func TestRegistryTombstoneHonorsSessionTTL(t *testing.T) {
	t.Run("revoke tombstone denies past 30m under a long horizon", func(t *testing.T) {
		base, cur := ttlTestClock()
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return *cur }
		r.SessionTTL = 2 * time.Hour
		r.Revoke("jti-x")
		*cur = base.Add(90 * time.Minute)
		if _, err := r.lookup("jti-x", "sub-x", 0); !errors.Is(err, ErrBootstrapRevoked) {
			t.Fatalf("tombstone lookup = %v, want revoked at 90m", err)
		}
	})

	t.Run("spent tombstone passes (unknown JTI)", func(t *testing.T) {
		base, cur := ttlTestClock()
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return *cur }
		r.SessionTTL = 2 * time.Hour
		r.Revoke("jti-x")
		*cur = base.Add(3 * time.Hour)
		if _, err := r.lookup("jti-x", "sub-x", 0); err != nil {
			t.Fatalf("spent tombstone lookup = %v, want nil", err)
		}
	})

	t.Run("default tombstone still dies at 30m", func(t *testing.T) {
		base, cur := ttlTestClock()
		r := NewBootstrapRegistry()
		r.Now = func() time.Time { return *cur }
		r.Revoke("jti-x")
		*cur = base.Add(31 * time.Minute)
		if _, err := r.lookup("jti-x", "sub-x", 0); err != nil {
			t.Fatalf("default tombstone lookup = %v, want nil past 30m", err)
		}
	})
}

func TestRegistrySubjectRevocationHorizonHonorsSessionTTL(t *testing.T) {
	base, cur := ttlTestClock()

	// RevokeSubject marks tracked records revoked AND remembers the
	// subject for untracked JTIs; the memory of the latter lives
	// one horizon past revocation.
	r := NewBootstrapRegistry()
	r.Now = func() time.Time { return *cur }
	r.SessionTTL = 2 * time.Hour
	r.RevokeSubject("sub-1")
	*cur = base.Add(90 * time.Minute)
	if _, err := r.lookup("jti-unknown", "sub-1", base.Unix()); !errors.Is(err, ErrBootstrapRevoked) {
		t.Fatalf("subject revocation lookup = %v, want revoked at 90m", err)
	}
	*cur = base.Add(3 * time.Hour)
	if _, err := r.lookup("jti-unknown", "sub-1", base.Unix()); err != nil {
		t.Fatalf("spent subject revocation lookup = %v, want nil", err)
	}
}
