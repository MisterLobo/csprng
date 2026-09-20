package server

// TKT-088 lifetime slice: the CSPRNG_BOOTSTRAP_SESSION_TTL knob is
// parsed once in newAuthService and threaded into BOTH halves
// together — the mint TTL and the registry horizon — so a dev 1y
// mint never lands in records that purge in 30m. Production (knob
// unset) wires the 30m constant on both halves.

import (
	"os"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
)

func TestNewAuthServiceBootstrapTTLWiring(t *testing.T) {
	t.Run("unset knob wires the 30m prod default on both halves", func(t *testing.T) {
		os.Unsetenv("CSPRNG_BOOTSTRAP_SESSION_TTL")
		svc := newAuthService(nil, []byte("0123456789abcdef0123456789abcdef"))
		if svc.Bootstrap.TTL != authz.BootstrapSessionTTL {
			t.Fatalf("mint TTL = %v, want %v", svc.Bootstrap.TTL, authz.BootstrapSessionTTL)
		}
		if svc.BootstrapSessions.SessionTTL != authz.BootstrapSessionTTL {
			t.Fatalf("registry horizon = %v, want %v", svc.BootstrapSessions.SessionTTL, authz.BootstrapSessionTTL)
		}
	})

	t.Run("dev 1y knob reaches mint and registry together", func(t *testing.T) {
		t.Setenv("CSPRNG_BOOTSTRAP_SESSION_TTL", "8760h")
		svc := newAuthService(nil, []byte("0123456789abcdef0123456789abcdef"))
		if svc.Bootstrap.TTL != 8760*time.Hour {
			t.Fatalf("mint TTL = %v, want 8760h", svc.Bootstrap.TTL)
		}
		if svc.BootstrapSessions.SessionTTL != 8760*time.Hour {
			t.Fatalf("registry horizon = %v, want 8760h", svc.BootstrapSessions.SessionTTL)
		}
	})

	t.Run("garbage and negative knobs fail closed to 30m", func(t *testing.T) {
		for _, v := range []string{"forever", "-5m", "0s", "30"} {
			t.Setenv("CSPRNG_BOOTSTRAP_SESSION_TTL", v)
			svc := newAuthService(nil, []byte("0123456789abcdef0123456789abcdef"))
			if svc.Bootstrap.TTL != authz.BootstrapSessionTTL {
				t.Fatalf("knob %q: mint TTL = %v, want 30m", v, svc.Bootstrap.TTL)
			}
			if svc.BootstrapSessions.SessionTTL != authz.BootstrapSessionTTL {
				t.Fatalf("knob %q: registry horizon = %v, want 30m", v, svc.BootstrapSessions.SessionTTL)
			}
		}
	})
}
