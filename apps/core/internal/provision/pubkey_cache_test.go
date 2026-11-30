package provision

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TKT-289a verifier pub-key cache: the boot write and the verifier read.
//
// The Valkey round trip needs a live server (or a RESP-speaking stand-in), so
// the hermetic tests below cover everything that must fail BEFORE the wire —
// the client option kit, the empty-key/empty-cache-key refusals, and the
// fail-closed CA resolution — plus one round trip against the package's
// existing TLS fake Valkey server (startFakeValkeyServer, provisioner_test.go),
// which is what makes the wire shape testable without starting a service.

// TestMintPubKeyClientOptionKit pins the option set the boot cache uses:
// single forced client, no client-side cache, no retries, the TKT-163
// username, a TLS config, and a bounded dial. A drift here changes the
// transport posture of the trust-root cache, so it is asserted rather than
// assumed.
func TestMintPubKeyClientOptionKit(t *testing.T) {
	opt, err := mintPubKeyClientOption("valkey.example:6380")
	if err != nil {
		t.Fatalf("mintPubKeyClientOption: %v", err)
	}
	if len(opt.InitAddress) != 1 || opt.InitAddress[0] != "valkey.example:6380" {
		t.Errorf("InitAddress = %v, want [valkey.example:6380]", opt.InitAddress)
	}
	if opt.Username != "default" {
		t.Errorf("Username = %q, want \"default\"", opt.Username)
	}
	if opt.ClientName != "csprng-mint-pubkey" {
		t.Errorf("ClientName = %q, want csprng-mint-pubkey", opt.ClientName)
	}
	if !opt.ForceSingleClient {
		t.Error("ForceSingleClient = false, want true")
	}
	if !opt.DisableCache {
		t.Error("DisableCache = false, want true")
	}
	if !opt.DisableRetry {
		t.Error("DisableRetry = false, want true")
	}
	if opt.TLSConfig == nil {
		t.Fatal("TLSConfig = nil, want a TLS config (TKT-091: Valkey is TLS-only)")
	}
	if opt.Dialer.Timeout == 0 {
		t.Error("Dialer.Timeout = 0, want a bounded dial")
	}
	if opt.Password == "" {
		t.Error("Password is empty — the credential must resolve (explicit → URL → dev default)")
	}
}

// TestPubKeyCacheRefusesEmptyInputsBeforeTheWire pins the two fail-closed
// guards that must not depend on a reachable Valkey: an empty cache key and an
// empty public key are refused, so a caller can never cache a null key (which a
// verifier would read as "key present but useless") or read an unnamed entry.
func TestPubKeyCacheRefusesEmptyInputsBeforeTheWire(t *testing.T) {
	ctx := context.Background()
	// A closed port: any attempt to dial would fail with a connection error,
	// so an error that is NOT a dial error proves the guard fired first.
	dead := "127.0.0.1:1"

	if err := StorePubKeyInValkey(ctx, dead, MintPubKeyCacheKey, []byte("   \n")); err == nil {
		t.Error("StorePubKeyInValkey accepted an empty public key")
	} else if !strings.Contains(err.Error(), "refusing to cache an empty public key") {
		t.Errorf("StorePubKeyInValkey empty-key error = %v, want the pre-wire refusal", err)
	}
	if err := StorePubKeyInValkey(ctx, dead, "  ", []byte("-----BEGIN PUBLIC KEY-----")); err == nil {
		t.Error("StorePubKeyInValkey accepted an empty cache key")
	} else if !strings.Contains(err.Error(), "empty cache key") {
		t.Errorf("StorePubKeyInValkey empty-cache-key error = %v, want the pre-wire refusal", err)
	}
	if _, err := ReadPubKeyFromValkey(ctx, dead, ""); err == nil {
		t.Error("ReadPubKeyFromValkey accepted an empty cache key")
	} else if !strings.Contains(err.Error(), "empty cache key") {
		t.Errorf("ReadPubKeyFromValkey empty-cache-key error = %v, want the pre-wire refusal", err)
	}
}

// TestPubKeyCacheCAFailClosed pins that a set-but-unreadable VALKEY_TLS_CA is
// an error before any dial (never a silent fallback to system roots, which
// would mask the misconfiguration as a handshake abort).
func TestPubKeyCacheCAFailClosed(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-ca.pem")
	t.Setenv("VALKEY_TLS_CA", missing)

	if _, err := mintPubKeyClientOption("127.0.0.1:1"); err == nil {
		t.Error("mintPubKeyClientOption accepted an unreadable VALKEY_TLS_CA")
	}
	if err := StorePubKeyInValkey(context.Background(), "127.0.0.1:1", MintPubKeyCacheKey, []byte("spki")); err == nil {
		t.Error("StorePubKeyInValkey accepted an unreadable VALKEY_TLS_CA")
	}
	if _, err := ReadPubKeyFromValkey(context.Background(), "127.0.0.1:1", MintPubKeyCacheKey); err == nil {
		t.Error("ReadPubKeyFromValkey accepted an unreadable VALKEY_TLS_CA")
	}
}

// TestPubKeyCacheRoundTrip drives the real valkey-go client against the
// package's TLS fake Valkey server: SET then GET through the same option kit
// the boot path uses, for BOTH credential-class cache keys. This is the
// strongest available evidence for the verifier read path without a live
// Valkey (house rule 5 forbids starting one).
func TestPubKeyCacheRoundTrip(t *testing.T) {
	valkeyTLSInsecureSkipVerify = true
	defer func() { valkeyTLSInsecureSkipVerify = false }()

	// The fake server is a RESP array reader; it answers the commands the
	// valkey-go client sends on init and on our ops.
	store := map[string]string{}
	addr := startFakeValkeyServer(t, func(conn net.Conn, elems []string) {
		if len(elems) == 0 {
			return
		}
		switch strings.ToUpper(elems[0]) {
		case "HELLO":
			// valkey-go opens with HELLO (RESP3) and requires a map reply;
			// the raw-RESP fake in provisioner_test.go never needed this
			// because provisionValkeyPrefix dials the socket itself.
			_, _ = conn.Write([]byte(
				"%5\r\n" +
					"$6\r\nserver\r\n$6\r\nvalkey\r\n" +
					"$7\r\nversion\r\n$5\r\n8.0.0\r\n" +
					"$5\r\nproto\r\n:3\r\n" +
					"$4\r\nrole\r\n$6\r\nmaster\r\n" +
					"$7\r\nmodules\r\n*0\r\n"))
		case "GET":
			v, ok := store[elems[1]]
			if !ok {
				_, _ = conn.Write([]byte("$-1\r\n"))
				return
			}
			_, _ = fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(v), v)
		case "SET":
			store[elems[1]] = elems[2]
			_, _ = conn.Write([]byte("+OK\r\n"))
		case "PING":
			_, _ = conn.Write([]byte("+PONG\r\n"))
		default:
			// AUTH, CLIENT SETNAME, and any other init command.
			_, _ = conn.Write([]byte("+OK\r\n"))
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for _, tc := range []struct{ key, pub string }{
		{MintPubKeyCacheKey, "-----BEGIN PUBLIC KEY-----\ncore\n-----END PUBLIC KEY-----\n"},
		{MintBootstrapPubKeyCacheKey, "-----BEGIN PUBLIC KEY-----\nbootstrap\n-----END PUBLIC KEY-----\n"},
	} {
		if err := StorePubKeyInValkey(ctx, addr, tc.key, []byte(tc.pub)); err != nil {
			t.Fatalf("StorePubKeyInValkey(%s): %v", tc.key, err)
		}
		got, err := ReadPubKeyFromValkey(ctx, addr, tc.key)
		if err != nil {
			t.Fatalf("ReadPubKeyFromValkey(%s): %v", tc.key, err)
		}
		if string(got) != tc.pub {
			t.Errorf("ReadPubKeyFromValkey(%s) = %q, want %q", tc.key, got, tc.pub)
		}
	}

	// A miss is an error, never an empty key handed to a verifier.
	if _, err := ReadPubKeyFromValkey(ctx, addr, "core:pubkey-absent"); err == nil {
		t.Error("ReadPubKeyFromValkey on a missing entry returned no error")
	}
}

// TestMintPubKeyCacheKeysAreDistinct pins the two cache keys apart: one entry
// cannot hold both credential classes' public keys.
func TestMintPubKeyCacheKeysAreDistinct(t *testing.T) {
	if MintPubKeyCacheKey == MintBootstrapPubKeyCacheKey {
		t.Fatalf("cache keys are identical (%q) — the two credential classes must not share one entry", MintPubKeyCacheKey)
	}
	for _, k := range []string{MintPubKeyCacheKey, MintBootstrapPubKeyCacheKey} {
		if strings.Contains(k, "{slug}") || strings.HasPrefix(k, "tenant") {
			t.Errorf("cache key %q looks tenant-scoped; the mint trust root is platform-scoped", k)
		}
	}
}

// TestPubKeyCacheEnvIsolation guards the tests above from a developer's ambient
// VALKEY_TLS_CA: the CA tests set the variable explicitly, and this test
// documents that the others must not depend on it being unset.
func TestPubKeyCacheEnvIsolation(t *testing.T) {
	if _, set := os.LookupEnv("VALKEY_TLS_CA"); set {
		t.Logf("VALKEY_TLS_CA is set in this environment (%s); CA-sensitive assertions set it explicitly", os.Getenv("VALKEY_TLS_CA"))
	}
}
