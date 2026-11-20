package main

// Hermetic tests for admin b1 mint-bootstrap: an in-memory fake
// implements the b1DB seam (dispatching on the shared query constants)
// and an httptest fixture stands in for OpenBao's Transit sign
// endpoint (real RSA-2048 key, RS256), so no live infra is required.
// Follows the b1_test.go idiom — stdlib testing, no external fixtures.

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/openbao"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ---------------------------------------------------------------------------
// fakeMintDB — read-only b1DB fake
// ---------------------------------------------------------------------------

type fakeMintDB struct {
	usersByTag map[string]string
	usersByID  map[string]string
	tenants    map[string]bool
	sessions   map[string]bootstrapSessionRow
	execErr    error
}

type bootstrapSessionRow struct {
	jti         string
	sub         string
	boundTenant string
	expiry      int64
}

func newFakeMintDB() *fakeMintDB {
	return &fakeMintDB{
		usersByTag: map[string]string{},
		usersByID:  map[string]string{},
		tenants:    map[string]bool{},
		sessions:   map[string]bootstrapSessionRow{},
	}
}

func (f *fakeMintDB) seedUser(id, email string) {
	f.usersByID[id] = id
	if email != "" {
		f.usersByTag[stubB1Tag(email)] = id
	}
}

func (f *fakeMintDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	switch sql {
	case b1QUserByLookup:
		id, ok := f.usersByTag[args[0].(string)]
		if !ok {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = id
			return nil
		}}
	case b1QTenantExists:
		id := args[0].(string)
		if !f.tenants[id] {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = id
			return nil
		}}
	case b1QUserExists:
		id := args[0].(string)
		if _, ok := f.usersByID[id]; !ok {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = id
			return nil
		}}
	}
	return fakeRow{scan: func(dest ...any) error { return fmt.Errorf("fakeMintDB: unexpected query %q", sql) }}
}

func (f *fakeMintDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if f.execErr != nil {
		return pgconn.CommandTag{}, f.execErr
	}
	if sql == authz.UpsertBootstrapSessionSQL {
		if len(args) != 4 {
			return pgconn.CommandTag{}, fmt.Errorf("fakeMintDB: upsert args = %d, want 4", len(args))
		}
		bound, _ := args[2].(string)
		f.sessions[args[0].(string)] = bootstrapSessionRow{
			jti: args[0].(string), sub: args[1].(string), boundTenant: bound, expiry: args[3].(int64),
		}
		return pgconn.CommandTag{}, nil
	}
	return pgconn.CommandTag{}, fmt.Errorf("fakeMintDB: unexpected exec %q", sql)
}

// ---------------------------------------------------------------------------
// mintTransitFixture — hermetic OpenBao Transit sign endpoint
// ---------------------------------------------------------------------------

type mintTransitFixture struct {
	srv  *httptest.Server
	key  *rsa.PrivateKey
	fail bool
}

func newMintTransitFixture(t *testing.T) *mintTransitFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA test key: %v", err)
	}
	f := &mintTransitFixture{key: key}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *mintTransitFixture) handle(w http.ResponseWriter, r *http.Request) {
	if f.fail {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"errors":["injected transit failure"]}`))
		return
	}
	body, _ := io.ReadAll(r.Body)
	var payload map[string]interface{}
	_ = json.Unmarshal(body, &payload)
	rawInput, _ := payload["input"].(string)
	msg, err := base64.StdEncoding.DecodeString(rawInput)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":["invalid base64 input"]}`))
		return
	}
	digest := sha256.Sum256(msg)
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"data": map[string]interface{}{
			"signature": "vault:v1:" + base64.StdEncoding.EncodeToString(sig),
		},
	})
}

func (f *mintTransitFixture) publicKeyPEM() []byte {
	pemBytes, err := x509.MarshalPKIXPublicKey(&f.key.PublicKey)
	if err != nil {
		panic(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pemBytes})
}

func (f *mintTransitFixture) client(t *testing.T) *openbao.TransitClient {
	t.Helper()
	c, err := openbao.NewTransitClient(openbao.TransitClientConfig{
		Addr:    f.srv.URL,
		Token:   "test-token",
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewTransitClient: %v", err)
	}
	return c
}

func (f *mintTransitFixture) bootstrapConfig(t *testing.T) authz.BootstrapConfig {
	t.Helper()
	return authz.BootstrapConfig{
		Transit: f.client(t),
		VerificationKeyFunc: func(kid string) (any, error) {
			if kid != authz.DefaultBootstrapKid {
				return nil, fmt.Errorf("unexpected kid %q", kid)
			}
			return jwt.ParseRSAPublicKeyFromPEM(f.publicKeyPEM())
		},
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func mintOpts(email, userID string, ttl time.Duration) mintBootstrapOptions {
	return mintBootstrapOptions{Email: email, UserID: userID, TTL: ttl}
}

func mintWithFixture(t *testing.T, f *mintTransitFixture, db *fakeMintDB, opts mintBootstrapOptions) (mintBootstrapResult, error) {
	t.Helper()
	return mintBootstrap(context.Background(), db, opts, stubB1Sealer{}, f.bootstrapConfig(t))
}

func parseMintHeader(t *testing.T, raw string) map[string]interface{} {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d segments, want 3", len(parts))
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode JWS header: %v", err)
	}
	var header map[string]interface{}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		t.Fatalf("unmarshal JWS header: %v", err)
	}
	return header
}

func runMintBootstrapCmd(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs(args)
	err = root.Execute()
	return outBuf.String(), errBuf.String(), err
}

// useFakeMintEnv overrides the production env seams so the command
// path runs against the fixture Transit client and the fake DB.
func useFakeMintEnv(t *testing.T, f *mintTransitFixture, db *fakeMintDB) {
	t.Helper()
	t.Setenv("ENV", "development")
	t.Setenv("CSPRNG_MINT_TRANSIT", "1")

	origBuild := mintBootstrapBuildTransit
	origEnsure := mintBootstrapEnsureKey
	origDB := mintBootstrapConnectDB
	origBlind := mintBootstrapNewBlind
	t.Cleanup(func() {
		mintBootstrapBuildTransit = origBuild
		mintBootstrapEnsureKey = origEnsure
		mintBootstrapConnectDB = origDB
		mintBootstrapNewBlind = origBlind
	})
	mintBootstrapBuildTransit = func() (*openbao.TransitClient, error) { return f.client(t), nil }
	mintBootstrapEnsureKey = func(c *openbao.TransitClient) error { return nil }
	mintBootstrapConnectDB = func(ctx context.Context) (b1DB, func(), error) { return db, func() {}, nil }
	mintBootstrapNewBlind = func() (authz.BlindIndexer, error) { return stubB1Sealer{}, nil }
}

// ---------------------------------------------------------------------------
// tests
// ---------------------------------------------------------------------------

func TestMintBootstrapUserID(t *testing.T) {
	f := newMintTransitFixture(t)
	db := newFakeMintDB()
	sub := uuid.New().String()
	db.seedUser(sub, "")

	res, err := mintWithFixture(t, f, db, mintOpts("", sub, authz.BootstrapSessionTTL))
	if err != nil {
		t.Fatalf("mintBootstrap: %v", err)
	}
	if res.Token == "" || res.JTI == "" {
		t.Fatal("empty token or jti")
	}
	if res.Sub != sub {
		t.Errorf("sub = %q, want %q", res.Sub, sub)
	}
	header := parseMintHeader(t, res.Token)
	if header["alg"] != "RS256" {
		t.Errorf("alg = %v, want RS256", header["alg"])
	}
	if header["kid"] != authz.DefaultBootstrapKid {
		t.Errorf("kid = %v, want %q", header["kid"], authz.DefaultBootstrapKid)
	}
	sess, err := authz.ValidateBootstrapCredential(res.Token, f.bootstrapConfig(t), nil)
	if err != nil {
		t.Fatalf("ValidateBootstrapCredential: %v", err)
	}
	if sess.Subject != sub || sess.JTI != res.JTI {
		t.Errorf("session = (%q, %q), want (%q, %q)", sess.Subject, sess.JTI, sub, res.JTI)
	}

	// Unknown --user-id fails closed.
	if _, err := mintWithFixture(t, f, db, mintOpts("", uuid.New().String(), authz.BootstrapSessionTTL)); err == nil {
		t.Error("unknown --user-id should fail")
	}
}

func TestMintBootstrapEmail(t *testing.T) {
	f := newMintTransitFixture(t)
	db := newFakeMintDB()
	sub := uuid.New().String()
	db.seedUser(sub, "founder@example.com")

	res, err := mintWithFixture(t, f, db, mintOpts("Founder@Example.com", "", authz.BootstrapSessionTTL))
	if err != nil {
		t.Fatalf("mintBootstrap: %v", err)
	}
	if res.Sub != sub {
		t.Errorf("sub = %q, want %q (folded email must resolve to the seeded user)", res.Sub, sub)
	}
	if res.Token == "" {
		t.Fatal("empty token")
	}
	sess, err := authz.ValidateBootstrapCredential(res.Token, f.bootstrapConfig(t), nil)
	if err != nil {
		t.Fatalf("ValidateBootstrapCredential: %v", err)
	}
	if sess.Subject != sub {
		t.Errorf("session subject = %q, want %q", sess.Subject, sub)
	}

	// Unknown --email fails closed.
	if _, err := mintWithFixture(t, f, db, mintOpts("nobody@example.com", "", authz.BootstrapSessionTTL)); err == nil {
		t.Error("unknown --email should fail")
	}
}

func TestMintBootstrapFlagValidation(t *testing.T) {
	f := newMintTransitFixture(t)
	db := newFakeMintDB()
	sub := uuid.New().String()
	db.seedUser(sub, "founder@example.com")

	cases := []mintBootstrapOptions{
		mintOpts("", "", authz.BootstrapSessionTTL),
		mintOpts("founder@example.com", sub, authz.BootstrapSessionTTL),
	}
	for _, opts := range cases {
		res, err := mintWithFixture(t, f, db, opts)
		if err == nil {
			t.Errorf("opts %+v: expected error, got %+v", opts, res)
		}
		if res.Token != "" {
			t.Errorf("opts %+v: token printed on validation failure: %q", opts, res.Token)
		}
	}

	// Command level: both flags set -> non-zero error, nothing on stdout.
	t.Setenv("ENV", "development")
	t.Setenv("CSPRNG_MINT_TRANSIT", "1")
	stdout, _, err := runMintBootstrapCmd(t, "b1", "mint-bootstrap", "--email", "founder@example.com", "--user-id", sub)
	if err == nil {
		t.Fatal("expected error with both flags set")
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty on flag validation failure", stdout)
	}
}

func TestMintBootstrapTTLBounds(t *testing.T) {
	f := newMintTransitFixture(t)
	db := newFakeMintDB()
	sub := uuid.New().String()
	db.seedUser(sub, "")

	for _, ttl := range []time.Duration{0, -time.Minute, 25 * time.Hour} {
		if _, err := mintWithFixture(t, f, db, mintOpts("", sub, ttl)); err == nil {
			t.Errorf("ttl %s: expected error, got success", ttl)
		}
	}

	res, err := mintWithFixture(t, f, db, mintOpts("", sub, authz.BootstrapSessionTTL))
	if err != nil {
		t.Fatalf("mintBootstrap with default ttl: %v", err)
	}
	parser := jwt.NewParser()
	mc := jwt.MapClaims{}
	tok, _, err := parser.ParseUnverified(res.Token, mc)
	if err != nil || tok == nil {
		t.Fatalf("ParseUnverified: %v", err)
	}
	exp, _ := mc["exp"].(float64)
	iat, _ := mc["iat"].(float64)
	if int64(exp-iat) != 1800 {
		t.Errorf("exp - iat = %d, want 1800 (30m default)", int64(exp-iat))
	}
}

// TestMintBootstrapCustomTTLReachesMint (TKT-316z): a validated --ttl must
// reach MintBootstrapCredential's exp claim. Regression for the bug where
// opts.TTL was validated but cfg.TTL was never set, so every credential —
// including --ttl 24h — silently kept the 30m default.
func TestMintBootstrapCustomTTLReachesMint(t *testing.T) {
	f := newMintTransitFixture(t)
	db := newFakeMintDB()
	sub := uuid.New().String()
	db.seedUser(sub, "")

	for _, ttl := range []time.Duration{time.Hour, 24 * time.Hour} {
		res, err := mintWithFixture(t, f, db, mintOpts("", sub, ttl))
		if err != nil {
			t.Fatalf("mintBootstrap ttl %s: %v", ttl, err)
		}
		parser := jwt.NewParser()
		mc := jwt.MapClaims{}
		tok, _, err := parser.ParseUnverified(res.Token, mc)
		if err != nil || tok == nil {
			t.Fatalf("ParseUnverified: %v", err)
		}
		exp, _ := mc["exp"].(float64)
		iat, _ := mc["iat"].(float64)
		if got := int64(exp - iat); got != int64(ttl.Seconds()) {
			t.Errorf("ttl %s: exp - iat = %d, want %d", ttl, got, int64(ttl.Seconds()))
		}
	}
}

func TestMintBootstrapTransitUnavailable(t *testing.T) {
	f := newMintTransitFixture(t)
	f.fail = true
	db := newFakeMintDB()
	sub := uuid.New().String()
	db.seedUser(sub, "")

	res, err := mintWithFixture(t, f, db, mintOpts("", sub, authz.BootstrapSessionTTL))
	if !errors.Is(err, authz.ErrBootstrapUnavailable) {
		t.Fatalf("err = %v, want ErrBootstrapUnavailable", err)
	}
	if res.Token != "" {
		t.Errorf("token = %q, want empty (no HS256 fallback token)", res.Token)
	}
}

func TestMintBootstrapNeverLogged(t *testing.T) {
	f := newMintTransitFixture(t)
	db := newFakeMintDB()
	sub := uuid.New().String()
	db.seedUser(sub, "")
	useFakeMintEnv(t, f, db)

	stdout, stderr, err := runMintBootstrapCmd(t, "b1", "mint-bootstrap", "--user-id", sub)
	if err != nil {
		t.Fatalf("mint-bootstrap command: %v", err)
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("stdout lines = %d, want exactly 1:\n%s", len(lines), stdout)
	}
	var token string
	for _, field := range strings.Fields(lines[0]) {
		if strings.HasPrefix(field, "token=") {
			token = strings.TrimPrefix(field, "token=")
		}
	}
	if token == "" {
		t.Fatalf("stdout line carries no token= field:\n%s", stdout)
	}
	if strings.Contains(stderr, token) {
		t.Fatal("stderr contains the token — the token must never be logged")
	}
	if !strings.Contains(stderr, "single-use") {
		t.Errorf("stderr missing the single-use warning:\n%s", stderr)
	}
}

func TestMintBootstrapProductionRefusal(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("CSPRNG_MINT_TRANSIT", "")

	stdout, _, err := runMintBootstrapCmd(t, "b1", "mint-bootstrap", "--user-id", uuid.New().String())
	if err == nil {
		t.Fatal("expected error in production without CSPRNG_MINT_TRANSIT=1")
	}
	if !strings.Contains(err.Error(), "CSPRNG_MINT_TRANSIT") {
		t.Errorf("err = %q, want it to name CSPRNG_MINT_TRANSIT", err)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty on production refusal", stdout)
	}
	if strings.Contains(stdout, "token=") {
		t.Error("stdout carries a token on production refusal")
	}
}

// TestMintBootstrapPersistsSessionRow — the jti printed to the operator
// must already exist in bootstrap_sessions at mint time (own-row
// PATCH/GET cannot bind an untracked jti; uniform 404 otherwise).
func TestMintBootstrapPersistsSessionRow(t *testing.T) {
	fx := newMintTransitFixture(t)
	db := newFakeMintDB()
	uid := uuid.NewString()
	db.seedUser(uid, "")
	res, err := mintWithFixture(t, fx, db, mintOpts("", uid, time.Hour))
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	row, ok := db.sessions[res.JTI]
	if !ok {
		t.Fatalf("minted jti %s has no bootstrap_sessions row", res.JTI)
	}
	if row.sub != uid || row.expiry != res.Expiry {
		t.Errorf("row = %+v, want sub %s and expiry %d", row, uid, res.Expiry)
	}
}

// TestMintBootstrapFailsClosedIfSessionRowCannotBeWritten — a
// credential must never be printed if its session row is unwritable.
func TestMintBootstrapFailsClosedIfSessionRowCannotBeWritten(t *testing.T) {
	fx := newMintTransitFixture(t)
	db := newFakeMintDB()
	db.execErr = errors.New("injected write fault")
	uid := uuid.NewString()
	db.seedUser(uid, "")
	_, err := mintWithFixture(t, fx, db, mintOpts("", uid, time.Hour))
	if err == nil || !strings.Contains(err.Error(), "register session row") {
		t.Fatalf("err = %v, want register-session-row failure", err)
	}
}

func TestMintBootstrapBoundTenant(t *testing.T) {
	fx := newMintTransitFixture(t)
	db := newFakeMintDB()
	uid, tid := uuid.NewString(), uuid.NewString()
	db.seedUser(uid, "")
	db.tenants[tid] = true
	res, err := mintWithFixture(t, fx, db, mintBootstrapOptions{UserID: uid, TTL: time.Hour, BoundTenant: tid})
	if err != nil {
		t.Fatalf("mint with --bound-tenant: %v", err)
	}
	row := db.sessions[res.JTI]
	if row.boundTenant != tid {
		t.Errorf("bound_tenant = %q, want %s", row.boundTenant, tid)
	}
}

func TestMintBootstrapBoundTenantUnknownFailsClosed(t *testing.T) {
	fx := newMintTransitFixture(t)
	db := newFakeMintDB()
	uid := uuid.NewString()
	db.seedUser(uid, "")
	_, err := mintWithFixture(t, fx, db, mintBootstrapOptions{UserID: uid, TTL: time.Hour, BoundTenant: uuid.NewString()})
	if err == nil || !strings.Contains(err.Error(), "unknown --bound-tenant") {
		t.Fatalf("err = %v, want unknown --bound-tenant", err)
	}
	if len(db.sessions) != 0 {
		t.Fatal("a failed mint wrote a session row")
	}
}

func TestValidateMintBootstrapBoundTenantShape(t *testing.T) {
	if err := validateMintBootstrapOptions(mintBootstrapOptions{UserID: uuid.NewString(), TTL: time.Hour, BoundTenant: "not-a-uuid"}); err == nil {
		t.Fatal("invalid --bound-tenant accepted")
	}
}
