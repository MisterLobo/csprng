package authz

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ---------------------------------------------------------------------
// ParseB1AdminEnv — pure-function tests for the env-list parser
// ---------------------------------------------------------------------

// TestParseB1AdminEnvEmptyProducesNil covers the empty-env
// short-circuit: an unset / empty CSPRNG_B1_ADMIN_USER_IDS
// returns (nil, nil) so the caller can skip the bootstrap
// silently. The slice brief says "if empty, skip the bootstrap
// silently" — this is the test that proves the parser is the
// right layer to enforce the short-circuit.
func TestParseB1AdminEnvEmptyProducesNil(t *testing.T) {
	got, err := ParseB1AdminEnv("")
	if err != nil {
		t.Errorf("ParseB1AdminEnv(\"\"): want nil error, got %v", err)
	}
	if got != nil {
		t.Errorf("ParseB1AdminEnv(\"\"): want nil slice, got %v", got)
	}
	if got, err := ParseB1AdminEnv("   "); err != nil || got != nil {
		t.Errorf("ParseB1AdminEnv(whitespace): want (nil, nil), got (%v, %v)", got, err)
	}
}

// TestParseB1AdminEnvHappyPath covers the canonical input: a
// comma-separated list of valid UUIDs. The function returns
// the parsed slice in input order (no sort) so the operator's
// intent is preserved.
func TestParseB1AdminEnvHappyPath(t *testing.T) {
	u1 := uuid.New().String()
	u2 := uuid.New().String()
	u3 := uuid.New().String()
	raw := strings.Join([]string{u1, u2, u3}, ",")
	got, err := ParseB1AdminEnv(raw)
	if err != nil {
		t.Fatalf("ParseB1AdminEnv(valid): %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d ids, want 3", len(got))
	}
	for i, want := range []string{u1, u2, u3} {
		if got[i].String() != want {
			t.Errorf("got[%d] = %s, want %s", i, got[i], want)
		}
	}
}

// TestParseB1AdminEnvWhitespaceTolerance covers the
// whitespace-handling: each entry is trimmed, so an operator
// can format the env value with spaces for readability.
func TestParseB1AdminEnvWhitespaceTolerance(t *testing.T) {
	u1 := uuid.New().String()
	u2 := uuid.New().String()
	got, err := ParseB1AdminEnv(" " + u1 + " ,  " + u2 + "  ")
	if err != nil {
		t.Fatalf("ParseB1AdminEnv(whitespace): %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d ids, want 2", len(got))
	}
}

// TestParseB1AdminEnvMalformedUUIDErrors covers the typed-error
// path: a single malformed entry produces a non-nil error so
// the operator's typo surfaces at startup, not at first B1
// admin request.
func TestParseB1AdminEnvMalformedUUIDErrors(t *testing.T) {
	if _, err := ParseB1AdminEnv("not-a-uuid"); err == nil {
		t.Errorf("ParseB1AdminEnv(malformed): want error, got nil")
	}
}

// TestParseB1AdminEnvTrailingCommaIgnoresEmptyEntry covers the
// trailing-comma case: an entry that is empty after trim is
// skipped rather than producing a parse error. Operators
// routinely leave a trailing comma when adding rows to a
// comma-separated env.
func TestParseB1AdminEnvTrailingCommaIgnoresEmptyEntry(t *testing.T) {
	u1 := uuid.New().String()
	got, err := ParseB1AdminEnv(u1 + ",")
	if err != nil {
		t.Errorf("ParseB1AdminEnv(trailing comma): %v", err)
	}
	if len(got) != 1 {
		t.Errorf("got %d ids, want 1", len(got))
	}
}

// ---------------------------------------------------------------------
// BootstrapB1Admins — SQL shape + best-effort error mapping
// ---------------------------------------------------------------------

// TestBootstrapB1AdminSQLShape asserts the rendered SQL
// matches the documented idempotency rule: ON CONFLICT (user_id)
// DO NOTHING. The shape is the canonical Postgres "ensure row
// exists" pattern — a re-run with the same env value is a
// no-op at the application level.
//
// Uses the in-package fake-driver *bun.DB so the test is DB-free.
func TestBootstrapB1AdminSQLShape(t *testing.T) {
	sqldb := newFakeBunDBForBootstrap(t)
	db := sqldb
	buf, err := db.NewRaw(bootstrapB1AdminSQL, uuid.New()).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))
	wantFragments := []string{
		`insert into public.b1_admins`,
		`(user_id, granted_at, granted_by, revoked_at, revoked_by)`,
		`values`,
		`on conflict (user_id) do nothing`,
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Errorf("BootstrapB1Admins SQL missing %q — got:\n%s", want, string(buf))
		}
	}
}

// TestBootstrapB1AdminsNilDBErrors covers the boundary check:
// a nil *bun.DB is rejected with a typed error so a
// misconfigured Run() fails fast at startup.
func TestBootstrapB1AdminsNilDBErrors(t *testing.T) {
	if err := BootstrapB1Admins(context.Background(), nil, []uuid.UUID{uuid.New()}); err == nil {
		t.Errorf("BootstrapB1Admins(nil db): want error, got nil")
	}
}

// TestBootstrapB1AdminsEmptySliceIsNoOp covers the silent-skip
// path: an empty userIDs list returns nil without touching the
// DB. The slice brief mandates this behaviour so an unset
// CSPRNG_B1_ADMIN_USER_IDS env does not require a DB connection.
func TestBootstrapB1AdminsEmptySliceIsNoOp(t *testing.T) {
	if err := BootstrapB1Admins(context.Background(), newFakeBunDBForBootstrap(t), nil); err != nil {
		t.Errorf("BootstrapB1Admins(nil slice): want nil, got %v", err)
	}
	if err := BootstrapB1Admins(context.Background(), newFakeBunDBForBootstrap(t), []uuid.UUID{}); err != nil {
		t.Errorf("BootstrapB1Admins(empty slice): want nil, got %v", err)
	}
}

// TestBootstrapB1AdminsZeroValueUUIDErrors covers the defensive
// check: a zero-value UUID in the input is rejected with a
// typed error so the operator's malformed env value surfaces at
// startup, not at first B1 admin request.
func TestBootstrapB1AdminsZeroValueUUIDErrors(t *testing.T) {
	if err := BootstrapB1Admins(context.Background(), newFakeBunDBForBootstrap(t), []uuid.UUID{uuid.Nil}); err == nil {
		t.Errorf("BootstrapB1Admins(uuid.Nil): want error, got nil")
	}
}

// ---------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------

// newFakeBunDBForBootstrap is a small wrapper around
// newFakeBunDB to keep the bootstrap test file self-contained.
// The fake-driver *bun.DB returns empty rows / no error on
// Exec, which is exactly the surface the SQL-shape test needs.
func newFakeBunDBForBootstrap(t *testing.T) *bun.DB {
	return newFakeBunDB(t)
}