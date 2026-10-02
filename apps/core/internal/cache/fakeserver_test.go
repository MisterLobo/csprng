package cache

// Hermetic RESP fake over net.Pipe (no network — in-process memory
// pipes only, so plain `go test ./...` never touches a socket).
//
// The fake speaks just enough server RESP to satisfy the real
// valkey-go client through the closed op-set: HELLO handshake
// (with AUTH), PING, GET, SET, DEL, EVALSHA/EVAL, CLIENT SETINFO.
// Every received command is recorded for wire-shape assertions
// (Lua script content, PX TTL args, AUTH shape, validation-before-
// wire). TLS variants terminate a test-CA handshake in-process;
// verification is never disabled (no InsecureSkipVerify anywhere).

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
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/resilience"
	valkey "github.com/valkey-io/valkey-go"
)

// fakeValkey is a scriptable single-key-space server. store holds
// string values (GET/SET); counters holds INCR state with fixed-
// window expiry (the EVAL path models PEXPIRE-on-first-create like
// the Lua script). password, when non-empty, is enforced on HELLO
// AUTH (wrong → -WRONGPASS, mirroring the server).
type fakeValkey struct {
	t        *testing.T
	mu       sync.Mutex
	commands [][]string
	store    map[string]string
	counters map[string]*fakeCounter
	password string
	// noscriptOnce makes the next EVALSHA fail with -NOSCRIPT (cold
	// script cache) to prove the EVAL fallback on the wire.
	noscriptOnce bool
	// hangGET makes GET block forever (server never replies) so the
	// client-side op timeout can be proven without network.
	hangGET bool
	// hangEVAL hangs EVALSHA/EVAL the same way: models "server may
	// have executed, reply lost" — the ambiguous class that must
	// NOT retry a non-idempotent op (INCR carve-out regression).
	hangEVAL bool
	// failOnce maps UPPER(op) → raw reply for the NEXT such command
	// only (consumed on use): scripted transient failures to prove
	// the resilience retry (then success) on the wire.
	failOnce map[string]string
	// failAlways maps UPPER(op) → raw reply for EVERY such command
	// (never consumed): scripted persistent failures to prove a
	// retryable class leaves no server-side mutation behind
	// (WRONGTYPE tripwire — C6/NUMKEYS 1).
	failAlways map[string]string
}

type fakeCounter struct {
	n         int64
	expiresAt time.Time
}

func newFakeValkey(t *testing.T) *fakeValkey {
	t.Helper()
	return &fakeValkey{
		t:        t,
		store:    make(map[string]string),
		counters: make(map[string]*fakeCounter),
	}
}

// recorded returns a copy of every command seen, in order, across
// all pooled connections.
func (f *fakeValkey) recorded() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]string, len(f.commands))
	copy(out, f.commands)
	return out
}

// userOps returns recorded non-init commands. Connection init
// (HELLO/CLIENT/…) is per-pooled-connection chatter the library
// emits eagerly in the background — invisible here so
// validation-before-wire assertions stay deterministic under any
// pool width.
func (f *fakeValkey) userOps() [][]string {
	var out [][]string
	for _, c := range f.recorded() {
		if len(c) == 0 {
			continue
		}
		switch strings.ToUpper(c[0]) {
		case "HELLO", "CLIENT", "AUTH", "SELECT", "READONLY":
			continue
		}
		out = append(out, c)
	}
	return out
}

// ops returns the recorded commands with name op (case-insensitive).
func (f *fakeValkey) ops(op string) [][]string {
	var out [][]string
	for _, c := range f.recorded() {
		if len(c) > 0 && strings.EqualFold(c[0], op) {
			out = append(out, c)
		}
	}
	return out
}

// serve speaks RESP on one piped connection until EOF (client
// Close) or a fatal test error.
func (f *fakeValkey) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		cmd, err := readCommand(r)
		if err != nil {
			return // EOF on client Close; anything else also ends this conn
		}
		f.mu.Lock()
		f.commands = append(f.commands, cmd)
		if reply, ok := f.failOnce[strings.ToUpper(cmd[0])]; ok && len(cmd) > 0 {
			delete(f.failOnce, strings.ToUpper(cmd[0]))
			f.mu.Unlock()
			if _, err := conn.Write([]byte(reply)); err != nil {
				return
			}
			continue
		}
		if reply, ok := f.failAlways[strings.ToUpper(cmd[0])]; ok && len(cmd) > 0 {
			f.mu.Unlock()
			if _, err := conn.Write([]byte(reply)); err != nil {
				return
			}
			continue
		}
		reply := f.replyLocked(cmd)
		f.mu.Unlock()
		if reply == "" {
			continue // hang: never reply (timeout tests)
		}
		if _, err := conn.Write([]byte(reply)); err != nil {
			return
		}
	}
}

// replyLocked computes the reply for cmd. Caller holds f.mu.
func (f *fakeValkey) replyLocked(cmd []string) string {
	if len(cmd) == 0 {
		return "-ERR empty command\r\n"
	}
	switch strings.ToUpper(cmd[0]) {
	case "HELLO":
		if !f.checkHelloAuth(cmd) {
			return "-WRONGPASS invalid username-password pair or user is disabled.\r\n"
		}
		return "%2\r\n+proto\r\n:3\r\n+version\r\n+8.0.0\r\n"
	case "CLIENT":
		return "+OK\r\n"
	case "PING":
		return "+PONG\r\n"
	case "GET":
		if f.hangGET {
			return ""
		}
		if len(cmd) < 2 {
			return "-ERR wrong number of arguments for 'get'\r\n"
		}
		v, ok := f.store[cmd[1]]
		if !ok {
			return "_\r\n" // RESP3 null → valkey.Nil miss
		}
		return fmt.Sprintf("$%d\r\n%s\r\n", len(v), v)
	case "SET":
		// SET key value [PX ms ...]: record only; TTL behavior is
		// asserted from the recorded args (wire-shape test), the
		// store keeps the value.
		if len(cmd) < 3 {
			return "-ERR wrong number of arguments for 'set'\r\n"
		}
		f.store[cmd[1]] = cmd[2]
		return "+OK\r\n"
	case "DEL":
		for _, k := range cmd[1:] {
			delete(f.store, k)
			delete(f.counters, k)
		}
		return fmt.Sprintf(":%d\r\n", len(cmd)-1)
	case "EVALSHA":
		if f.hangEVAL {
			return ""
		}
		if f.noscriptOnce {
			f.noscriptOnce = false
			return "-NOSCRIPT No matching script. Please use EVAL.\r\n"
		}
		return f.evalLocked(cmd, true)
	case "EVAL":
		if f.hangEVAL {
			return ""
		}
		return f.evalLocked(cmd, false)
	default:
		return fmt.Sprintf("-ERR unknown command '%s'\r\n", cmd[0])
	}
}

// checkHelloAuth enforces HELLO [AUTH user pass]. An empty fake
// password means a fully open server (accepts any/no AUTH —
// hermetic convenience; production and dev servers always require
// a password). A set password must match exactly.
func (f *fakeValkey) checkHelloAuth(cmd []string) bool {
	if f.password == "" {
		return true
	}
	for i := 0; i < len(cmd); i++ {
		if strings.EqualFold(cmd[i], "AUTH") {
			user, pass := "", ""
			if i+2 < len(cmd) {
				// AUTH user pass
				user, pass = cmd[i+1], cmd[i+2]
			} else if i+1 < len(cmd) {
				// AUTH pass (RESP2 single-arg form)
				pass = cmd[i+1]
			}
			_ = user
			return pass == f.password
		}
	}
	return false
}

// evalLocked models the incrScript semantics: EVAL[SHA] <sha|script>
// 1 <key> <ttl-ms> → INCR + PEXPIRE-on-first-create, then PTTL.
// It returns the script's {count, pttl-ms} table as a two-element
// integer array. Wrong arity or non-numeric TTL is a server ERR
// (client validation must prevent these; the fake double-guards).
func (f *fakeValkey) evalLocked(cmd []string, _ bool) string {
	if len(cmd) != 5 || cmd[2] != "1" {
		return "-ERR wrong arity for lua counter (want EVAL[SHA] body 1 key ttl-ms)\r\n"
	}
	key := cmd[3]
	ms, err := strconv.ParseInt(cmd[4], 10, 64)
	if err != nil || ms <= 0 {
		return "-ERR ttl-ms must be a positive integer\r\n"
	}
	e, ok := f.counters[key]
	if !ok || !time.Now().Before(e.expiresAt) {
		e = &fakeCounter{expiresAt: time.Now().Add(time.Duration(ms) * time.Millisecond)}
		f.counters[key] = e
	}
	e.n++
	remaining := e.expiresAt.Sub(time.Now())
	if remaining < 0 {
		remaining = 0
	}
	return fmt.Sprintf("*2\r\n:%d\r\n:%d\r\n", e.n, remaining.Milliseconds())
}

// readCommand parses one RESP array-of-bulk-strings (the only shape
// the client emits).
func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("fake valkey: expected array, got %q", line)
	}
	n, err := strconv.Atoi(strings.TrimPrefix(line, "*"))
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("fake valkey: bad array length %q", line)
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		hdr = strings.TrimSuffix(strings.TrimSuffix(hdr, "\n"), "\r")
		if !strings.HasPrefix(hdr, "$") {
			return nil, fmt.Errorf("fake valkey: expected bulk string, got %q", hdr)
		}
		ln, err := strconv.Atoi(strings.TrimPrefix(hdr, "$"))
		if err != nil || ln < 0 {
			return nil, fmt.Errorf("fake valkey: bad bulk length %q", hdr)
		}
		buf := make([]byte, ln+2)
		for off := 0; off < len(buf); {
			m, err := r.Read(buf[off:])
			if err != nil {
				return nil, err
			}
			off += m
		}
		out = append(out, string(buf[:ln]))
	}
	return out, nil
}

// pipeDialer returns a valkey DialCtxFn that serves each pooled
// connection from the fake over a fresh net.Pipe (in-process; no
// sockets). When tlsCfg is non-nil the client end is TLS-wrapped
// here — the library delegates wrapping to DialCtxFn (valkey.go
// dial) — against srvTLS on the server end.
func (f *fakeValkey) pipeDialer(srvTLS *tls.Config) func(ctx context.Context, addr string, dialer *net.Dialer, tlsCfg *tls.Config) (net.Conn, error) {
	return func(ctx context.Context, addr string, dialer *net.Dialer, tlsCfg *tls.Config) (net.Conn, error) {
		c, s := net.Pipe()
		var serverEnd net.Conn = s
		if srvTLS != nil {
			if tlsCfg == nil {
				_ = c.Close()
				_ = s.Close()
				return nil, fmt.Errorf("fake valkey: server is TLS but client offered plaintext (correctly refused)")
			}
			serverEnd = tls.Server(s, srvTLS)
			go func() {
				// Best-effort handshake so a failing client
				// handshake surfaces client-side (the typed
				// TLS error under test), not as a server hang.
				_ = serverEnd.(*tls.Conn).Handshake()
			}()
			c = tls.Client(c, tlsCfg)
		} else if tlsCfg != nil {
			_ = c.Close()
			_ = s.Close()
			return nil, fmt.Errorf("fake valkey: client offered TLS to a plaintext server (correctly refused)")
		}
		go f.serve(serverEnd)
		return c, nil
	}
}

// pipeConn builds a real valkey-go client against the fake,
// returning construction errors raw (callers classify them —
// AUTH/TLS fail-fast tests assert on these).
func pipeConn(t *testing.T, f *fakeValkey, offer string, srvTLS *tls.Config, clientTLS *tls.Config) (valkey.Client, error) {
	t.Helper()
	conn, err := valkey.NewClient(valkey.ClientOption{
		InitAddress:       []string{"fakevalkey:6380"},
		Username:          "default",
		Password:          offer,
		ClientName:        "test",
		TLSConfig:         clientTLS,
		ForceSingleClient: true,
		DisableCache:      true,
		DisableRetry:      true,
		DialCtxFn:         f.pipeDialer(srvTLS),
	})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { conn.Close() })
	return conn, nil
}

// pipeClient builds a pipeConn (offering password to a fake that
// enforces it, or a wrongPassword to prove AUTH failures) plus the
// cache.Client wrapper. Fast budgets keep failure tests quick.
func pipeClient(t *testing.T, f *fakeValkey, password, wrongPassword string, srvTLS *tls.Config, clientTLS *tls.Config) *Client {
	t.Helper()
	f.password = password
	offer := password
	if wrongPassword != "" {
		offer = wrongPassword
	}
	conn, err := pipeConn(t, f, offer, srvTLS, clientTLS)
	if err != nil {
		t.Fatalf("pipe client build: %v", err)
	}
	c, err := New("acme", conn, resilience.RetryConfig{
		MaxAttempts:     3,
		InitialInterval: time.Millisecond,
		MaxInterval:     5 * time.Millisecond,
		Multiplier:      2.0,
	}, nil, 200*time.Millisecond, 2*time.Second)
	if err != nil {
		t.Fatalf("cache.New: %v", err)
	}
	return c
}

// testPKI mints a throwaway CA + server cert for test-name in-process
// (never written outside t.TempDir) and returns the CA file path
// (for BuildTLSConfig) plus the server tls.Config.
func testPKI(t *testing.T, serverName string) (caFile string, srvTLS *tls.Config) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "tkt163-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srvTpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: serverName},
		DNSNames:     []string{serverName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	srvKeyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: srvKeyDER})
	srvCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caFile = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return caFile, &tls.Config{Certificates: []tls.Certificate{srvCert}}
}
