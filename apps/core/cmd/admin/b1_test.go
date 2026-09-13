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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeB1User struct {
	id          string
	email       string
	displayName string
}

type fakeB1Admin struct {
	grantedBy string // "" = NULL (root bootstrap)
	revoked   bool
}

type fakeB1DB struct {
	usersByEmail map[string]*fakeB1User
	usersByID    map[string]*fakeB1User
	admins       map[string]*fakeB1Admin
	nextID       int
}

func newFakeB1DB() *fakeB1DB {
	return &fakeB1DB{
		usersByEmail: map[string]*fakeB1User{},
		usersByID:    map[string]*fakeB1User{},
		admins:       map[string]*fakeB1Admin{},
	}
}

func (f *fakeB1DB) seedAdmin(userID, email, grantedBy string, revoked bool) {
	u := &fakeB1User{id: userID, email: email}
	f.usersByEmail[email] = u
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
	case b1QUserByEmail:
		email := args[0].(string)
		u, ok := f.usersByEmail[email]
		if !ok {
			return noRows()
		}
		return fakeRow{scan: func(dest ...any) error {
			*(dest[0].(*string)) = u.id
			*(dest[1].(*string)) = u.email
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
		email := args[1].(string)
		if _, dup := f.usersByEmail[email]; dup {
			return fakeRow{scan: func(dest ...any) error {
				return fmt.Errorf(`duplicate key value violates unique constraint "users_email_uidx"`)
			}}
		}
		var name string
		if args[2] != nil {
			name = args[2].(string)
		}
		u := &fakeB1User{id: id, email: email, displayName: name}
		f.usersByEmail[email] = u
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

func grantOpts(email, userID, grantedBy, displayName string) b1GrantOptions {
	return b1GrantOptions{Email: email, UserID: userID, GrantedBy: grantedBy, DisplayName: displayName}
}

func mustContain(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err.Error(), want)
	}
}

func TestB1GrantRootOnEmptyTable(t *testing.T) {
	db := newFakeB1DB()
	res, err := grantB1Admin(context.Background(), db, grantOpts("root@example.com", "", "", "Root"))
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
	if _, err := grantB1Admin(context.Background(), db, grantOpts("root@example.com", "", "", "")); err != nil {
		t.Fatalf("root grant: %v", err)
	}
	_, err := grantB1Admin(context.Background(), db, grantOpts("second@example.com", "", "", ""))
	mustContain(t, err, "second root")
}

func TestB1GrantUnknownGranterRefused(t *testing.T) {
	db := newFakeB1DB()
	if _, err := grantB1Admin(context.Background(), db, grantOpts("root@example.com", "", "", "")); err != nil {
		t.Fatalf("root grant: %v", err)
	}
	_, err := grantB1Admin(context.Background(), db,
		grantOpts("alice@example.com", "", "11111111-1111-4111-8111-111111111111", ""))
	mustContain(t, err, "not an active b1 admin")
}

func TestB1GrantRevokedGranterRefused(t *testing.T) {
	db := newFakeB1DB()
	rootID := "11111111-1111-4111-8111-111111111111"
	db.seedAdmin(rootID, "root@example.com", "", true) // revoked root
	_, err := grantB1Admin(context.Background(), db, grantOpts("alice@example.com", "", rootID, ""))
	mustContain(t, err, "not an active b1 admin")
}

func TestB1GrantSelfGrantRefused(t *testing.T) {
	db := newFakeB1DB()
	rootID := "11111111-1111-4111-8111-111111111111"
	aliceID := "22222222-2222-4222-8222-222222222222"
	db.seedAdmin(rootID, "root@example.com", "", false)
	db.usersByEmail["alice@example.com"] = &fakeB1User{id: aliceID, email: "alice@example.com"}
	db.usersByID[aliceID] = db.usersByEmail["alice@example.com"]
	_, err := grantB1Admin(context.Background(), db, grantOpts("alice@example.com", "", aliceID, ""))
	mustContain(t, err, "self-grant")
}

func TestB1GrantIdempotentRegrant(t *testing.T) {
	db := newFakeB1DB()
	ctx := context.Background()
	root, err := grantB1Admin(ctx, db, grantOpts("root@example.com", "", "", ""))
	if err != nil {
		t.Fatalf("root grant: %v", err)
	}
	alice, err := grantB1Admin(ctx, db, grantOpts("alice@example.com", "", root.UserID, "Alice"))
	if err != nil {
		t.Fatalf("grant alice: %v", err)
	}
	if alice.Status != b1StatusCreated {
		t.Fatalf("first grant status = %q, want created", alice.Status)
	}
	again, err := grantB1Admin(ctx, db, grantOpts("alice@example.com", "", root.UserID, ""))
	if err != nil {
		t.Fatalf("re-grant: %v", err)
	}
	if again.Status != b1StatusAlreadyActive {
		t.Errorf("re-grant status = %q, want already-active", again.Status)
	}
	if again.UserID != alice.UserID {
		t.Errorf("re-grant user_id = %q, want %q", again.UserID, alice.UserID)
	}
	if len(db.usersByEmail) != 2 {
		t.Errorf("users = %d, want 2 (no duplicate on re-run)", len(db.usersByEmail))
	}
}

func TestB1GrantRevivedFromRevoked(t *testing.T) {
	db := newFakeB1DB()
	ctx := context.Background()
	root, err := grantB1Admin(ctx, db, grantOpts("root@example.com", "", "", ""))
	if err != nil {
		t.Fatalf("root grant: %v", err)
	}
	second, err := grantB1Admin(ctx, db, grantOpts("second@example.com", "", root.UserID, ""))
	if err != nil {
		t.Fatalf("grant second: %v", err)
	}
	// Revoke out of band (revocation is direct SQL by design).
	db.admins[second.UserID].revoked = true

	alice, err := grantB1Admin(ctx, db, grantOpts("alice@example.com", "", root.UserID, ""))
	if err != nil {
		t.Fatalf("grant alice: %v", err)
	}
	revived, err := grantB1Admin(ctx, db, grantOpts("second@example.com", "", alice.UserID, ""))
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
	ctx := context.Background()
	if _, err := grantB1Admin(ctx, db, grantOpts("root@example.com", "", "", "")); err != nil {
		t.Fatalf("root grant: %v", err)
	}
	_, err := grantB1Admin(ctx, db, grantOpts(
		"root@example.com", "33333333-3333-4333-8333-333333333333", "11111111-1111-4111-8111-111111111111", ""))
	mustContain(t, err, "already belongs to user")
}

func TestB1GrantValidation(t *testing.T) {
	db := newFakeB1DB()
	ctx := context.Background()
	if _, err := grantB1Admin(ctx, db, grantOpts("", "", "", "")); err == nil {
		t.Error("empty email should fail")
	}
	if _, err := grantB1Admin(ctx, db, grantOpts("not-an-email", "", "", "")); err == nil {
		t.Error("malformed email should fail")
	}
	if _, err := grantB1Admin(ctx, db, grantOpts("a@example.com", "not-a-uuid", "", "")); err == nil {
		t.Error("malformed --user-id should fail")
	}
	if _, err := grantB1Admin(ctx, db, grantOpts("a@example.com", "", "not-a-uuid", "")); err == nil {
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

// TestB1GrantConnectFailure covers the thin CLI adapter's DB-dial failure
// path through the built binary (buildAdminBinary idiom): with an
// unroutable DATABASE_URL the command must fail loudly before any query.
func TestB1GrantConnectFailure(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "b1", "grant", "--email", "root@example.com")
	cmd.Env = append(os.Environ(), "DATABASE_URL=postgres://csprng:csprng@127.0.0.1:1/csprng?connect_timeout=2")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected non-zero exit without a database")
	}
	if !strings.Contains(string(out), "failed to connect") {
		t.Errorf("output missing connect failure:\n%s", out)
	}
}
