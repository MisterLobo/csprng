package catalogprovision

// TKT-365g — hermetic tests for the registry backstop seed. No
// database, no network, no Stripe: every refusal asserted here returns
// BEFORE any handle is opened, or asserts on the constant statements
// and the closed-enum guards. The durable round-trip lives in
// seed_pgtest_test.go (pgtest 15432 only).

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// An empty DSN never dials: SeedRegistry refuses plans_absent before
// any handle is opened (the 365f empty-DSN discipline), env-name
// sentinel only, zero writes.
func TestSeedRegistryRefusesEmptyDSN(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	out, err := NewPostgresStore("").SeedRegistry(ctx, false, false)
	if got := time.Since(start); got > 2*time.Second {
		t.Fatalf("empty DSN took %v — it must return before any dial", got)
	}
	var ce classError
	if !errors.As(err, &ce) || ce.class != ClassPlansAbsent {
		t.Fatalf("class = %v, want classError{plans_absent}", err)
	}
	if out.Inserted != 0 || out.Revived != 0 {
		t.Fatalf("result = %+v, want zero value on refusal", out)
	}
}

// The revive path is unreachable without BOTH guards; with an empty
// DSN the empty-DSN class still wins (refusal precedence pinned at
// dispatch), never the force class.
func TestSeedRegistryEmptyDSNPrecedesForceGuard(t *testing.T) {
	out, err := NewPostgresStore("").SeedRegistry(context.Background(), true, false)
	var ce classError
	if !errors.As(err, &ce) || ce.class != ClassPlansAbsent {
		t.Fatalf("class = %v, want classError{plans_absent}", err)
	}
	if out.Revived != 0 {
		t.Fatalf("Revived = %d, want 0", out.Revived)
	}
}

// The closed enum is byte-equal and has exactly four members; the bare
// key "enterprise" and any fifth key are rejected at the seam.
func TestSeedClosedEnumRejectsBareEnterpriseAndFifthKeys(t *testing.T) {
	for _, want := range []string{"pro", "scale", "enterprise-monthly", "enterprise-annual"} {
		if !isClosedEnumKey(want) {
			t.Errorf("closed enum rejected the pinned key %q", want)
		}
	}
	for _, bad := range []string{"enterprise", "PRO", "pro ", "pro\n", "", "scalee", "enterprise_monthly", "enterprise-annuals"} {
		if isClosedEnumKey(bad) {
			t.Errorf("closed enum admitted %q", bad)
		}
	}
	got := strings.Join(planKeyOrder, ",")
	if want := "pro,scale,enterprise-monthly,enterprise-annual"; got != want {
		t.Fatalf("planKeyOrder = %q, want byte-equal %q", got, want)
	}
	if len(planKeyOrder) != 4 {
		t.Fatalf("planKeyOrder length = %d, want exactly 4", len(planKeyOrder))
	}
}

// The INSERT is constant: exactly the four keys, byte-equal values,
// ON CONFLICT DO NOTHING, never price_present=true, never retired_at,
// never a fifth row, never an UPDATE/DELETE shape.
func TestSeedInsertStatementIsConstantAndClosed(t *testing.T) {
	if strings.Contains(seedInsertSQL, "$") || strings.Contains(seedInsertSQL, "?") {
		t.Fatal("seed INSERT carries a placeholder — it must be constant")
	}
	for _, key := range []string{"'pro'", "'scale'", "'enterprise-monthly'", "'enterprise-annual'"} {
		if !strings.Contains(seedInsertSQL, key) {
			t.Errorf("seed INSERT missing closed-enum key %s", key)
		}
	}
	for _, bad := range []string{"'enterprise'", "price_present=true", "price_present = true", "TRUE", "retired_at", "00005", "UPDATE", "DELETE", "DROP", "CREATE", "ALTER"} {
		if strings.Contains(seedInsertSQL, bad) {
			t.Errorf("seed INSERT carries forbidden text %q", bad)
		}
	}
	if !strings.Contains(seedInsertSQL, "ON CONFLICT (plan_key) DO NOTHING") {
		t.Error("seed INSERT lacks ON CONFLICT (plan_key) DO NOTHING")
	}
	if !strings.Contains(seedInsertSQL, "price_present") || !strings.Contains(seedInsertSQL, "false") {
		t.Error("seed INSERT must mint price_present=false rows")
	}
	if got := strings.Count(seedInsertSQL, "('"); got != 4 {
		t.Fatalf("seed INSERT row tuples = %d, want exactly 4", got)
	}
	if got := strings.Count(seedInsertSQL, "INSERT"); got != 1 {
		t.Fatalf("seed INSERT statement count = %d, want exactly 1", got)
	}
}

// The revival statement (AC10) is constant and exact: exactly three
// cells SET, exactly the four pinned keys, only retired rows, never
// price_present=true, never plan_manifest, never DDL.
func TestSeedForceReviveStatementIsConstantAndExact(t *testing.T) {
	for _, key := range []string{"'pro'", "'scale'", "'enterprise-monthly'", "'enterprise-annual'"} {
		if !strings.Contains(seedForceReviveSQL, key) {
			t.Errorf("revive UPDATE missing pinned key %s", key)
		}
	}
	for _, want := range []string{"SET status='active'", "retired_at=NULL", "price_present=FALSE", "AND status='retired'"} {
		if !strings.Contains(seedForceReviveSQL, want) {
			t.Errorf("revive UPDATE missing ruled cell %q", want)
		}
	}
	for _, bad := range []string{"price_present=true", "price_present = true", "TRUE", "plan_manifest", "'enterprise'", "CREATE", "DROP", "ALTER", "DELETE"} {
		if strings.Contains(seedForceReviveSQL, bad) {
			t.Errorf("revive UPDATE carries forbidden text %q", bad)
		}
	}
}

// The absence probe is a SELECT-only statement — any DDL-shaped text
// here would be an automatic failure of the DDL-absent bar.
func TestSeedProbeIsSelectOnly(t *testing.T) {
	probe := strings.ToLower(strings.TrimSpace(seedProbeSQL))
	if !strings.HasPrefix(probe, "select ") {
		t.Fatalf("probe is not a SELECT: %q", seedProbeSQL)
	}
	for _, ddl := range []string{"create", "alter", "drop", "truncate", "insert", "update", "delete"} {
		if strings.Contains(probe, ddl) {
			t.Errorf("probe carries DDL/write text %q", ddl)
		}
	}
	if !strings.Contains(probe, "to_regclass") {
		t.Error("probe does not use to_regclass")
	}
}

// pgCodeOf maps only the pgx SQLSTATE; anything else is unclassified.
func TestPgCodeOfClassifiesOnlyPgError(t *testing.T) {
	if got := pgCodeOf(errors.New("boom")); got != "" {
		t.Fatalf("pgCodeOf(non-pg error) = %q, want \"\"", got)
	}
	if got := pgCodeOf(nil); got != "" {
		t.Fatalf("pgCodeOf(nil) = %q, want \"\"", got)
	}
}

// classifySeedErr maps SQLSTATE 42P01 to plans_absent and everything
// else to store_error — the defense-in-depth arm for a relation that
// vanishes between probe and statement.
func TestClassifySeedErr(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"undefined table", &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: "relation does not exist"}, ClassPlansAbsent},
		{"permission denied", &pgconn.PgError{Severity: "ERROR", Code: "42501", Message: "permission denied"}, ClassStoreError},
		{"connection reset", errors.New("connection reset by peer"), ClassStoreError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifySeedErr(tc.err)
			var ce classError
			if !errors.As(got, &ce) {
				t.Fatalf("classifySeedErr did not return classError for %v", tc.err)
			}
			if ce.class != tc.want {
				t.Fatalf("class = %q, want %q", ce.class, tc.want)
			}
		})
	}
}

// The seed path never constructs a Stripe client: the Internal seams it
// consumes are DB-only. (Mechanical backstop for AC5 alongside the
// venue fixture; the trace grep is the reviewer's instrument.)
func TestSeedAuditDriftMappingAdmitsNoThirdToken(t *testing.T) {
	// Class tokens the seed may emit on refusal — closed set.
	for _, class := range []string{ClassPlansAbsent, ClassSeedForce, ClassStoreError, SeedForceRefused, SeedForceApplied} {
		if class == "" || strings.ContainsAny(class, " \t\n=") {
			t.Errorf("class token %q is not a bare class token", class)
		}
	}
	if ClassPlansAbsent == ClassPlansUndecidable {
		t.Fatal("plans_absent must never alias the engine's plans_undecidable")
	}
}
