package main

// Hermetic tests for admin b1 grant: an in-memory fake implements the b1DB
// seam (dispatching on the shared query constants), so no live Postgres is
// required. Follows the admin_test.go idiom — stdlib testing, no external
// fixtures.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// stubB1Sealer is the hermetic stand-in for the production
// Transit-backed seal (BlindIndexService + L3 encryptor): the tag
// is a deterministic function of the FOLDED email, mirroring the
// fold-then-seal contract grantB1Admin enforces.
type stubB1Sealer struct {
	tagErr error
	encErr error
}

func stubB1Tag(email string) string { return "tag:" + authz.NormalizeEmail(email) }
func stubB1Ct(email string) string  { return "ct:" + authz.NormalizeEmail(email) }

func (s stubB1Sealer) BlindIndexEmailLookup(_ context.Context, email string) (string, error) {
	if s.tagErr != nil {
		return "", s.tagErr
	}
	return stubB1Tag(email), nil
}

func (s stubB1Sealer) EncryptEmail(_ context.Context, email string) (string, error) {
	if s.encErr != nil {
		return "", s.encErr
	}
	return stubB1Ct(email), nil
}

type fakeB1User struct {
	id    string
	email string
	tag   string
}

type fakeB1Admin struct {
	grantedBy string // "" = NULL (root bootstrap)
	revoked   bool
}

type fakeB1DB struct {
	usersByTag map[string]*fakeB1User
	usersByID  map[string]*fakeB1User
	admins     map[string]*fakeB1Admin
	nextID     int
}

func newFakeB1DB() *fakeB1DB {
	return &fakeB1DB{
		usersByTag: map[string]*fakeB1User{},
		usersByID:  map[string]*fakeB1User{},
		admins:     map[string]*fakeB1Admin{},
	}
}

func (f *fakeB1DB) seedAdmin(userID, email, grantedBy string, revoked bool) {
	u := &fakeB1User{id: userID, email: email, tag: stubB1Tag(email)}
	f.usersByTag[u.tag] = u
	f.usersByID[userID] = u
	f.admins[userID] = &fakeB1Admin{grantedBy: grantedBy, revoked: revoked}
}

type fakeRow struct {
	scan func(dest ...any) error
}

func (r fakeRow) Scan(dest ...any) error { return r.scan(dest...) }

func noRows() pgx.Row {
	return fakeRow{scan: func(dest ...any) error { return pgx.ErrNoRows }}
}

func (f *fakeB1DB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	switch sql {
	case b1QUserByLookup:
		tag := args[0].(string)
		u, ok := f.usersByTag[tag]
		if !ok {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = u.id
			return nil
		}}
	case b1QUserInsert:
		var id string
		if args[0] != nil {
			id = args[0].(string)
		} else {
			f.nextID++
			id = fmt.Sprintf("00000000-0000-4000-8000-%012d", f.nextID)
		}
		tag := args[1].(string)
		if _, dup := f.usersByTag[tag]; dup {
			return fakeRow{scan: func(dest ...any) error {
				return fmt.Errorf(`duplicate key value violates unique constraint "users_email_lookup_uidx"`)
			}}
		}
		if args[2] == nil || args[2].(string) == "" {
			return fakeRow{scan: func(dest ...any) error {
				return fmt.Errorf(`null value in column "encrypted_email" violates not-null constraint`)
			}}
		}
		u := &fakeB1User{id: id, tag: tag}
		f.usersByTag[tag] = u
		f.usersByID[id] = u
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = id
			return nil
		}}
	case b1QAdminCount:
		n := int64(len(f.admins))
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*int64)) = n
			return nil
		}}
	case b1QAdminByUser:
		uid := args[0].(string)
		a, ok := f.admins[uid]
		if !ok {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			if a.grantedBy == "" {
				*(dest[0].(*any)) = nil
			} else {
				*(dest[0].(*any)) = a.grantedBy
			}
			if a.revoked {
				*(dest[1].(*any)) = time.Now()
			} else {
				*(dest[1].(*any)) = nil
			}
			return nil
		}}
	case b1QGranterLive:
		uid := args[0].(string)
		a, ok := f.admins[uid]
		if !ok || a.revoked {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*int)) = 1
			return nil
		}}
	}
	return fakeRow{scan: func(dest ...any) error { return fmt.Errorf("fakeB1DB: unexpected query %q", sql) }}
}

func (f *fakeB1DB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	uid := args[0].(string)
	var granter string
	if len(args) > 1 && args[1] != nil {
		granter = args[1].(string)
	}
	switch sql {
	case b1QAdminInsert:
		if _, dup := f.admins[uid]; dup {
			return pgconn.CommandTag{}, fmt.Errorf(`duplicate key value violates unique constraint "b1_admins_pkey"`)
		}
		f.admins[uid] = &fakeB1Admin{grantedBy: granter}
		return pgconn.CommandTag{}, nil
	case b1QAdminRevive:
		a, ok := f.admins[uid]
		if !ok {
			return pgconn.CommandTag{}, fmt.Errorf("fakeB1DB: revive of missing admin %s", uid)
		}
		a.revoked = false
		a.grantedBy = granter
		return pgconn.CommandTag{}, nil
	}
	return pgconn.CommandTag{}, fmt.Errorf("fakeB1DB: unexpected exec %q", sql)
}

func grantOpts(email, userID, grantedBy string) b1GrantOptions {
	return b1GrantOptions{Email: email, UserID: userID, GrantedBy: grantedBy}
}

func grantWithStub(t *testing.T, db *fakeB1DB, opts b1GrantOptions) (b1GrantResult, error) {
	t.Helper()
	return grantB1Admin(context.Background(), db, opts, stubB1Sealer{}, stubB1Sealer{})
}

// filterEnv drops entries with any of the given prefixes (used to
// force the sealer gate in binary-level tests regardless of the
// developer's ambient OpenBao env).
func filterEnv(env []string, prefixes ...string) []string {
	out := env[:0]
	for _, kv := range env {
		drop := false
		for _, p := range prefixes {
			if strings.HasPrefix(kv, p) {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

func mustContain(t *testing.T, err error, want string) {	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err.Error(), want)
	}
}

func TestB1GrantRootOnEmptyTable(t *testing.T) {
	db := newFakeB1DB()
	res, err := grantWithStub(t, db, grantOpts("root@example.com", "", ""))
	if err != nil {
		t.Fatalf("root grant: %v", err)
	}
	if res.Status != b1StatusCreated {
		t.Errorf("status = %q, want %q", res.Status, b1StatusCreated)
	}
	if res.GrantedBy != "" {
		t.Errorf("granted_by = %q, want empty (NULL root bootstrap)", res.GrantedBy)
	}
	if res.UserID == "" {
		t.Error("user_id empty")
	}
	a := db.admins[res.UserID]
	if a == nil || a.revoked || a.grantedBy != "" {
		t.Errorf("admin row not stored as active root: %+v", a)
	}
}

func TestB1GrantSecondNullRefused(t *testing.T) {
	db := newFakeB1DB()
	if _, err := grantWithStub(t, db, grantOpts("root@example.com", "", "")); err != nil {
		t.Fatalf("root grant: %v", err)
	}
	_, err := grantWithStub(t, db, grantOpts("second@example.com", "", ""))
	mustContain(t, err, "second root")
}

func TestB1GrantUnknownGranterRefused(t *testing.T) {
	db := newFakeB1DB()
	if _, err := grantWithStub(t, db, grantOpts("root@example.com", "", "")); err != nil {
		t.Fatalf("root grant: %v", err)
	}
	_, err := grantWithStub(t, db,
		grantOpts("alice@example.com", "", "11111111-1111-4111-8111-111111111111"))
	mustContain(t, err, "not an active b1 admin")
}

func TestB1GrantRevokedGranterRefused(t *testing.T) {
	db := newFakeB1DB()
	rootID := "11111111-1111-4111-8111-111111111111"
	db.seedAdmin(rootID, "root@example.com", "", true) // revoked root
	_, err := grantWithStub(t, db, grantOpts("alice@example.com", "", rootID))
	mustContain(t, err, "not an active b1 admin")
}

func TestB1GrantSelfGrantRefused(t *testing.T) {
	db := newFakeB1DB()
	rootID := "11111111-1111-4111-8111-111111111111"
	aliceID := "22222222-2222-4222-8222-222222222222"
	db.seedAdmin(rootID, "root@example.com", "", false)
	db.usersByTag[stubB1Tag("alice@example.com")] = &fakeB1User{id: aliceID, email: "alice@example.com", tag: stubB1Tag("alice@example.com")}
	db.usersByID[aliceID] = db.usersByTag[stubB1Tag("alice@example.com")]
	_, err := grantWithStub(t, db, grantOpts("alice@example.com", "", aliceID))
	mustContain(t, err, "self-grant")
}

func TestB1GrantIdempotentRegrant(t *testing.T) {
	db := newFakeB1DB()
	root, err := grantWithStub(t, db, grantOpts("root@example.com", "", ""))
	if err != nil {
		t.Fatalf("root grant: %v", err)
	}
	alice, err := grantWithStub(t, db, grantOpts("alice@example.com", "", root.UserID))
	if err != nil {
		t.Fatalf("grant alice: %v", err)
	}
	if alice.Status != b1StatusCreated {
		t.Fatalf("first grant status = %q, want created", alice.Status)
	}
	again, err := grantWithStub(t, db, grantOpts("alice@example.com", "", root.UserID))
	if err != nil {
		t.Fatalf("re-grant: %v", err)
	}
	if again.Status != b1StatusAlreadyActive {
		t.Errorf("re-grant status = %q, want already-active", again.Status)
	}
	if again.UserID != alice.UserID {
		t.Errorf("re-grant user_id = %q, want %q", again.UserID, alice.UserID)
	}
	if len(db.usersByTag) != 2 {
		t.Errorf("users = %d, want 2 (no duplicate on re-run)", len(db.usersByTag))
	}
}

func TestB1GrantRevivedFromRevoked(t *testing.T) {
	db := newFakeB1DB()
	root, err := grantWithStub(t, db, grantOpts("root@example.com", "", ""))
	if err != nil {
		t.Fatalf("root grant: %v", err)
	}
	second, err := grantWithStub(t, db, grantOpts("second@example.com", "", root.UserID))
	if err != nil {
		t.Fatalf("grant second: %v", err)
	}
	// Revoke out of band (revocation is direct SQL by design).
	db.admins[second.UserID].revoked = true

	alice, err := grantWithStub(t, db, grantOpts("alice@example.com", "", root.UserID))
	if err != nil {
		t.Fatalf("grant alice: %v", err)
	}
	revived, err := grantWithStub(t, db, grantOpts("second@example.com", "", alice.UserID))
	if err != nil {
		t.Fatalf("revive: %v", err)
	}
	if revived.Status != b1StatusRevived {
		t.Errorf("status = %q, want revived", revived.Status)
	}
	if revived.GrantedBy != alice.UserID {
		t.Errorf("granted_by = %q, want new granter %q", revived.GrantedBy, alice.UserID)
	}
	if db.admins[second.UserID].revoked {
		t.Error("admin row still revoked after revive")
	}
}

func TestB1GrantEmailConflictLoudError(t *testing.T) {
	db := newFakeB1DB()
	if _, err := grantWithStub(t, db, grantOpts("root@example.com", "", "")); err != nil {
		t.Fatalf("root grant: %v", err)
	}
	_, err := grantWithStub(t, db, grantOpts(
		"root@example.com", "33333333-3333-4333-8333-333333333333", "11111111-1111-4111-8111-111111111111"))
	mustContain(t, err, "already belongs to user")
}

// TestB1GrantFoldedEmailConverges pins fold-then-seal: mixed-case
// input seals to the same email_lookup tag as the folded form, so
// the second grant converges on the existing row (already-active),
// matching the production read path that folds before tagging.
func TestB1GrantFoldedEmailConverges(t *testing.T) {
	db := newFakeB1DB()
	root, err := grantWithStub(t, db, grantOpts("root@example.com", "", ""))
	if err != nil {
		t.Fatalf("root grant: %v", err)
	}
	first, err := grantWithStub(t, db, grantOpts("Alice@Example.com", "", root.UserID))
	if err != nil {
		t.Fatalf("first grant: %v", err)
	}
	if first.Status != b1StatusCreated {
		t.Fatalf("first status = %q, want created", first.Status)
	}
	second, err := grantB1Admin(context.Background(), db,
		grantOpts("alice@example.com", "", root.UserID), stubB1Sealer{}, stubB1Sealer{})
	if err != nil {
		t.Fatalf("folded re-grant: %v", err)
	}
	if second.Status != b1StatusAlreadyActive {
		t.Errorf("folded re-grant status = %q, want already-active", second.Status)
	}
	if second.UserID != first.UserID {
		t.Errorf("folded re-grant user_id = %q, want %q", second.UserID, first.UserID)
	}
}

// TestB1GrantNilSealerRefused pins the fail-closed rule: without a
// blind-index sealer the grant refuses before any query —
// post-000014 a tagless users write is impossible, so the tool
// must not attempt one.
func TestB1GrantNilSealerRefused(t *testing.T) {
	db := newFakeB1DB()
	_, err := grantB1Admin(context.Background(), db, grantOpts("root@example.com", "", ""), nil, nil)
	mustContain(t, err, "sealer unavailable")
	if len(db.usersByTag) != 0 {
		t.Errorf("refused grant wrote %d users row(s)", len(db.usersByTag))
	}
}

func TestB1GrantValidation(t *testing.T) {
	db := newFakeB1DB()
	if _, err := grantWithStub(t, db, grantOpts("", "", "")); err == nil {
		t.Error("empty email should fail")
	}
	if _, err := grantWithStub(t, db, grantOpts("not-an-email", "", "")); err == nil {
		t.Error("malformed email should fail")
	}
	if _, err := grantWithStub(t, db, grantOpts("a@example.com", "not-a-uuid", "")); err == nil {
		t.Error("malformed --user-id should fail")
	}
	if _, err := grantWithStub(t, db, grantOpts("a@example.com", "", "not-a-uuid")); err == nil {
		t.Error("malformed --granted-by should fail")
	}
}

func TestB1GrantHelpDocumentsPolicy(t *testing.T) {
	root := newRootCmd()
	found, _, err := root.Find([]string{"b1", "grant"})
	if err != nil || found == nil {
		t.Fatalf("b1 grant command not found: %v", err)
	}
	for _, want := range []string{"Single-root policy", "Revocation is out of scope"} {
		if !strings.Contains(found.Long, want) {
			t.Errorf("--help Long missing %q", want)
		}
	}
}

// TestB1GrantSealerGateBeforeDial covers the thin CLI adapter's
// startup order through the built binary (buildAdminBinary idiom):
// the blind-index sealer gates BEFORE the DB dial (Slice 0 anchor
// reconciliation, TKT-141 — NewBlindIndexService dials OpenBao at
// construction, so without OPENBAO_ADDR the command must fail
// loudly before any query or any dial). With an unroutable
// DATABASE_URL AND no OpenBao env, the sealer gate fires first.
func TestB1GrantSealerGateBeforeDial(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "b1", "grant", "--email", "root@example.com")
	env := append(os.Environ(), "DATABASE_URL=postgres://csprng:csprng@127.0.0.1:1/csprng?connect_timeout=2")
	env = filterEnv(env, "OPENBAO_ADDR=", "OPENBAO_TOKEN=")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected non-zero exit without a sealer")
	}
	if !strings.Contains(string(out), "blind-index service unavailable") {
		t.Errorf("output missing sealer gate failure:\n%s", out)
	}
}
