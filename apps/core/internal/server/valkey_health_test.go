// Hermetic Valkey TLS-probe tests (TKT-094).
//
// The probe dials TLS unconditionally, so every fake here speaks TLS
// with a self-signed cert generated in-test (no live infra, no repo
// secrets). VALKEY_TLS_CA points at the generated cert PEM via t.Setenv;
// VALKEY_PASSWORD / VALKEY_URL are set per-test for the precedence
// table. Tests are sequential (no t.Parallel) because they mutate
// process env via t.Setenv.
package server

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// issueValkeyTestCert generates a self-signed CA-capable cert for
// 127.0.0.1/localhost. The cert PEM doubles as the VALKEY_TLS_CA trust
// input; the key PEM feeds the fake server's tls.Certificate.
func issueValkeyTestCert(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "valkey-health-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM
}

// writeValkeyTestCA writes certPEM to a temp file and points VALKEY_TLS_CA
// at it for the duration of the test.
func writeValkeyTestCA(t *testing.T, certPEM []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test-ca.crt")
	require.NoError(t, os.WriteFile(path, certPEM, 0o600))
	t.Setenv("VALKEY_TLS_CA", path)
}

// unsetEnv removes key for the duration of the test (t.Setenv cannot
// express "unset", which the password/CA fallback paths need).
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	require.NoError(t, os.Unsetenv(key))
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, old)
		}
	})
}

// readRESPCommand reads one RESP inline-array command (*<n> + n bulk
// strings), returning the argv and the exact raw bytes received.
func readRESPCommand(r *bufio.Reader) (argv []string, raw string, err error) {
	var sb strings.Builder
	head, err := r.ReadString('\n')
	if err != nil {
		return nil, "", err
	}
	sb.WriteString(head)
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(head), "*"))
	if err != nil {
		return nil, sb.String(), fmt.Errorf("expected RESP array, got %q", strings.TrimSpace(head))
	}
	for i := 0; i < n; i++ {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, sb.String(), err
		}
		sb.WriteString(hdr)
		ln, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(hdr), "$"))
		if err != nil {
			return nil, sb.String(), fmt.Errorf("expected bulk string, got %q", strings.TrimSpace(hdr))
		}
		payload := make([]byte, ln+2) // trailing \r\n
		if _, err := io.ReadFull(r, payload); err != nil {
			return nil, sb.String(), err
		}
		sb.Write(payload)
		argv = append(argv, string(payload[:ln]))
	}
	return argv, sb.String(), nil
}

// valkeyFakeServer is a single-connection fake TLS+RESP Valkey: it
// requires AUTH (user `default`) and answers PING with pingReply.
type valkeyFakeServer struct {
	addr string
	done chan struct{}

	mu   sync.Mutex
	cmds [][]string
	raws []string
}

func (s *valkeyFakeServer) recorded() (cmds [][]string, raws []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.cmds...), append([]string(nil), s.raws...)
}

// startValkeyFakeTLS serves one TLS connection: AUTH against password,
// PING with pingReply, anything else -ERR. It closes done when the
// connection terminates.
func startValkeyFakeTLS(t *testing.T, certPEM, keyPEM []byte, password, pingReply string) *valkeyFakeServer {
	t.Helper()
	if pingReply == "" {
		pingReply = "+PONG\r\n"
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	require.NoError(t, err)
	lis, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })

	s := &valkeyFakeServer{addr: lis.Addr().String(), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		conn, err := lis.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		defer lis.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		r := bufio.NewReader(conn)
		for {
			argv, raw, err := readRESPCommand(r)
			if err != nil {
				return
			}
			s.mu.Lock()
			s.cmds = append(s.cmds, argv)
			s.raws = append(s.raws, raw)
			s.mu.Unlock()

			var reply string
			switch {
			case len(argv) > 0 && strings.EqualFold(argv[0], "AUTH"):
				if len(argv) == 3 && argv[1] == "default" && argv[2] == password {
					reply = "+OK\r\n"
				} else {
					reply = "-WRONGPASS invalid username-password pair or user is disabled.\r\n"
				}
			case len(argv) > 0 && strings.EqualFold(argv[0], "PING"):
				reply = pingReply
			default:
				reply = "-ERR unknown command\r\n"
			}
			if _, err := conn.Write([]byte(reply)); err != nil {
				return
			}
		}
	}()
	return s
}

// TestValkeyCheckerTLSAuthThenPing is the TKT-094 happy path: TLS dial,
// *3 AUTH default <pw>, PING → +PONG over the same connection, in that
// order, with the exact AUTH wire shape.
func TestValkeyCheckerTLSAuthThenPing(t *testing.T) {
	certPEM, keyPEM := issueValkeyTestCert(t)
	writeValkeyTestCA(t, certPEM)
	const pw = "s3cret-pw"
	s := startValkeyFakeTLS(t, certPEM, keyPEM, pw, "")
	t.Setenv("VALKEY_PASSWORD", pw)
	unsetEnv(t, "VALKEY_URL")

	require.NoError(t, ValkeyChecker(s.addr).Check(context.Background()))

	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("fake server did not terminate")
	}
	cmds, raws := s.recorded()
	require.Len(t, cmds, 2, "probe must issue exactly AUTH then PING")
	require.Equal(t, []string{"AUTH", "default", pw}, cmds[0])
	require.Equal(t, []string{"PING"}, cmds[1])
	require.Equal(t, fmt.Sprintf("*3\r\n$4\r\nAUTH\r\n$7\r\ndefault\r\n$%d\r\n%s\r\n", len(pw), pw), raws[0],
		"AUTH must use the *3 default-user shape shared with the provisioner")
}

// TestValkeyCheckerPasswordPrecedence pins VALKEY_PASSWORD → VALKEY_URL →
// dev-default resolution against a fake that only accepts the expected
// password.
func TestValkeyCheckerPasswordPrecedence(t *testing.T) {
	certPEM, keyPEM := issueValkeyTestCert(t)
	writeValkeyTestCA(t, certPEM)

	cases := []struct {
		name     string
		password string // VALKEY_PASSWORD ("" = unset)
		url      string // VALKEY_URL ("" = unset)
		want     string // password the fake must receive
	}{
		{name: "explicit password wins over URL", password: "pw-explicit", url: "rediss://default:pw-from-url@127.0.0.1:6380", want: "pw-explicit"},
		{name: "URL password when no explicit password", password: "", url: "rediss://default:pw-from-url@127.0.0.1:6380", want: "pw-from-url"},
		{name: "dev default when neither set", password: "", url: "", want: "valkey-dev-password"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.password != "" {
				t.Setenv("VALKEY_PASSWORD", tc.password)
			} else {
				unsetEnv(t, "VALKEY_PASSWORD")
			}
			if tc.url != "" {
				t.Setenv("VALKEY_URL", tc.url)
			} else {
				unsetEnv(t, "VALKEY_URL")
			}
			s := startValkeyFakeTLS(t, certPEM, keyPEM, tc.want, "")
			require.NoError(t, ValkeyChecker(s.addr).Check(context.Background()))
			select {
			case <-s.done:
			case <-time.After(5 * time.Second):
				t.Fatal("fake server did not terminate")
			}
			cmds, _ := s.recorded()
			require.NotEmpty(t, cmds)
			require.Equal(t, []string{"AUTH", "default", tc.want}, cmds[0])
		})
	}
}

// TestValkeyCheckerWrongPassword pins the failure taxonomy: a -WRONGPASS
// reply surfaces the server text (not a bare nil/EOF) and the probe
// stops before PING.
func TestValkeyCheckerWrongPassword(t *testing.T) {
	certPEM, keyPEM := issueValkeyTestCert(t)
	writeValkeyTestCA(t, certPEM)
	s := startValkeyFakeTLS(t, certPEM, keyPEM, "correct-pw", "")
	t.Setenv("VALKEY_PASSWORD", "wrong-pw")
	unsetEnv(t, "VALKEY_URL")

	err := ValkeyChecker(s.addr).Check(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "AUTH failed")
	require.Contains(t, err.Error(), "WRONGPASS", "error must carry the server reply line")

	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("fake server did not terminate")
	}
	cmds, _ := s.recorded()
	require.Len(t, cmds, 1, "probe must not PING after rejected AUTH")
}

// TestValkeyCheckerNoAuthOnPing pins the PING-side taxonomy: when the
// server answers PING with -NOAUTH, the reply text (not a generic
// failure) is reported.
func TestValkeyCheckerNoAuthOnPing(t *testing.T) {
	certPEM, keyPEM := issueValkeyTestCert(t)
	writeValkeyTestCA(t, certPEM)
	const pw = "s3cret-pw"
	s := startValkeyFakeTLS(t, certPEM, keyPEM, pw, "-NOAUTH Authentication required.\r\n")
	t.Setenv("VALKEY_PASSWORD", pw)
	unsetEnv(t, "VALKEY_URL")

	err := ValkeyChecker(s.addr).Check(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "NOAUTH", "PING error must carry the server reply line")
}

// TestValkeyCheckerAuthEOF pins the original TKT-094 symptom shape: the
// server closes without an AUTH reply, and the probe reports AUTH failed
// with the EOF attached (actionable, not a bare nil).
func TestValkeyCheckerAuthEOF(t *testing.T) {
	certPEM, keyPEM := issueValkeyTestCert(t)
	writeValkeyTestCA(t, certPEM)
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	require.NoError(t, err)
	lis, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	require.NoError(t, err)
	defer lis.Close()
	go func() {
		conn, err := lis.Accept()
		if err != nil {
			return
		}
		// Complete the handshake, then vanish without replying: the
		// probe's AUTH read must surface EOF.
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 256)
		_, _ = conn.Read(buf)
		_ = conn.Close()
	}()
	t.Setenv("VALKEY_PASSWORD", "whatever")
	unsetEnv(t, "VALKEY_URL")

	err = ValkeyChecker(lis.Addr().String()).Check(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "AUTH failed")
	require.Contains(t, err.Error(), "EOF")
}

// TestValkeyCheckerRequiresTLS pins TLS-only posture (no plaintext-6379
// fallback): against a plaintext RESP server the TLS handshake fails.
func TestValkeyCheckerRequiresTLS(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer lis.Close()
	go func() {
		conn, err := lis.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 512)
		_, _ = conn.Read(buf) // swallow the ClientHello, never answer
	}()
	unsetEnv(t, "VALKEY_TLS_CA") // system roots; handshake fails long before trust matters
	unsetEnv(t, "VALKEY_PASSWORD")
	unsetEnv(t, "VALKEY_URL")

	err = ValkeyChecker(lis.Addr().String()).Check(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "TLS dial")
}

// TestValkeyCheckerCAFailClosed pins config.LoadValkeyCACert semantics
// at the probe boundary: set-but-unreadable and set-but-invalid CA
// inputs are actionable errors, never silent fallback.
func TestValkeyCheckerCAFailClosed(t *testing.T) {
	t.Setenv("VALKEY_PASSWORD", "whatever")
	unsetEnv(t, "VALKEY_URL")

	t.Run("unreadable path", func(t *testing.T) {
		t.Setenv("VALKEY_TLS_CA", filepath.Join(t.TempDir(), "does-not-exist.crt"))
		err := ValkeyChecker("127.0.0.1:1").Check(context.Background())
		require.Error(t, err)
		require.Contains(t, err.Error(), "VALKEY_TLS_CA")
	})

	t.Run("invalid PEM", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "bad-ca.crt")
		require.NoError(t, os.WriteFile(path, []byte("not a PEM block\n"), 0o600))
		t.Setenv("VALKEY_TLS_CA", path)
		err := ValkeyChecker("127.0.0.1:1").Check(context.Background())
		require.Error(t, err)
		require.Contains(t, err.Error(), "no valid certificates")
	})
}

// TestValkeyCheckerUnsetCAUsesSystemRoots pins the unset side of
// fail-closed: with no VALKEY_TLS_CA the probe verifies against system
// roots (no insecure skip), so our private test cert is rejected as an
// unknown authority.
func TestValkeyCheckerUnsetCAUsesSystemRoots(t *testing.T) {
	certPEM, keyPEM := issueValkeyTestCert(t)
	unsetEnv(t, "VALKEY_TLS_CA")
	unsetEnv(t, "VALKEY_PASSWORD")
	unsetEnv(t, "VALKEY_URL")
	s := startValkeyFakeTLS(t, certPEM, keyPEM, "valkey-dev-password", "")

	err := ValkeyChecker(s.addr).Check(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown authority")
}
